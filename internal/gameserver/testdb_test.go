package gameserver

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"rf4server/internal/store"
)

var gameserverTestDBRoot string

func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "rf4-gameserver-test-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	gameserverTestDBRoot = root
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}

type testDBTemplateKind int

const (
	testDBMigrated testDBTemplateKind = iota
	testDBItems
	testDBSkills
	testDBRecipes
)

// testDBTemplateSlot 缓存一份模板库的路径，每个 kind 只构建一次。
type testDBTemplateSlot struct {
	once sync.Once
	path string
	err  error
}

// testDBTemplates 按 testDBTemplateKind 下标取槽位。必须显式按枚举长度分配：
// 写成 [...]struct{...}{} 会得到长度为 0 的数组，任何 kind 都越界，
// 依赖静态目录的用例会全部静默 SKIP 而不是失败（2026-11-06 实测）。
var testDBTemplates = make([]testDBTemplateSlot, int(testDBRecipes)+1)

func testDBTemplatePath(kind testDBTemplateKind) (string, error) {
	if kind < 0 || int(kind) >= len(testDBTemplates) {
		return "", fmt.Errorf("未知测试数据库模板: %d", kind)
	}
	slot := &testDBTemplates[kind]
	slot.once.Do(func() {
		names := map[testDBTemplateKind]string{
			testDBMigrated: "migrated.db",
			testDBItems:    "item-def.db",
			testDBSkills:   "skills.db",
			testDBRecipes:  "recipes.db",
		}
		slot.path = filepath.Join(gameserverTestDBRoot, names[kind])
		slot.err = buildTestDBTemplate(slot.path, testDBTemplateTables(kind))
	})
	return slot.path, slot.err
}

func testDBTemplateTables(kind testDBTemplateKind) []string {
	switch kind {
	case testDBItems:
		return []string{"item_def"}
	case testDBSkills:
		return []string{"item_def", "skill_def", "skill_cat_def"}
	case testDBRecipes:
		// shop_item：贩卖机配方（*_vend）按货架价收费，ShelfPriceLowest 需要它。
		return []string{"item_def", "recipe", "shop_item"}
	default:
		return nil
	}
}

func buildTestDBTemplate(path string, staticTables []string) error {
	// 带静态数据的模板从已关闭的基础库派生，避免重复运行整套迁移。
	if len(staticTables) > 0 {
		base, err := testDBTemplatePath(testDBMigrated)
		if err != nil {
			return err
		}
		if err := copyTestDBFile(base, path); err != nil {
			return err
		}
	}
	db, err := store.Open(path)
	if err != nil {
		return err
	}
	defer db.Close()
	if len(staticTables) == 0 {
		return db.Migrate()
	}
	staticPath := staticTestDBPath()
	if _, err := db.SQL.Exec(`ATTACH DATABASE ? AS src`, staticPath); err != nil {
		return fmt.Errorf("附加静态库: %w", err)
	}
	for _, table := range staticTables {
		if _, err := db.SQL.Exec(`INSERT OR IGNORE INTO main.` + table + ` SELECT * FROM src.` + table); err != nil {
			_, _ = db.SQL.Exec(`DETACH DATABASE src`)
			return fmt.Errorf("导入静态表 %s: %w", table, err)
		}
	}
	// INSERT ... SELECT 只复制数据，补回静态库按物品 ID 查询的索引。
	if _, err := db.SQL.Exec(`CREATE INDEX idx_item_def_itemid ON item_def(item_id)`); err != nil {
		return err
	}
	if _, err := db.SQL.Exec(`DETACH DATABASE src`); err != nil {
		return err
	}
	_, err = db.SQL.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

func seedTestDBFile(t *testing.T, path string, kind testDBTemplateKind) {
	t.Helper()
	template, err := testDBTemplatePath(kind)
	if err != nil {
		t.Fatalf("准备测试数据库模板: %v", err)
	}
	if err := copyTestDBFile(template, path); err != nil {
		t.Fatalf("复制测试数据库: %v", err)
	}
}

func openMigratedTestDB(t *testing.T) *store.DB {
	t.Helper()
	return openTestDBFromTemplate(t, testDBMigrated)
}

func openItemTestDB(t *testing.T) *store.DB {
	t.Helper()
	return openTestDBFromTemplate(t, testDBItems)
}

func openSkillCraftTestDB(t *testing.T) *store.DB {
	t.Helper()
	return openTestDBFromTemplate(t, testDBSkills)
}

func openRecipeTestDB(t *testing.T) *store.DB {
	t.Helper()
	return openTestDBFromTemplate(t, testDBRecipes)
}

func staticTestDBPath() string {
	return filepath.Join("..", "..", "server_data", "static.sqlite3")
}

// sampleForShort 在 -short 下截取稳定前缀，正常测试仍覆盖完整集合。
func sampleForShort[T any](t *testing.T, values []T, n int) []T {
	t.Helper()
	if !testing.Short() || len(values) <= n {
		return values
	}
	t.Logf("-short: 抽样 %d/%d", n, len(values))
	return values[:n]
}

// openStaticDBAtPath 打开已有主库并只读挂载静态资料库。
func openStaticDBAtPath(t *testing.T, path string) *store.DB {
	t.Helper()
	db, err := store.OpenWithStatic(path, staticTestDBPath())
	if err != nil {
		t.Fatalf("打开测试 SQLite（只读静态库）: %v", err)
	}
	if err := db.EnableStaticReadOnly(t.Context()); err != nil {
		_ = db.Close()
		t.Fatalf("启用测试静态库只读保护: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// openStaticTestDB 只复制小型迁移库，静态资料表通过只读 ATTACH 复用
// server_data/static.sqlite3。适用于只读 item_def/recipe 等静态表、
// 但会写入玩家表的用例，避免每次测试复制整份静态资料。
func openStaticTestDB(t *testing.T) *store.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	seedTestDBFile(t, path, testDBMigrated)
	return openStaticDBAtPath(t, path)
}

func openTestDBFromTemplate(t *testing.T, kind testDBTemplateKind) *store.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	seedTestDBFile(t, path, kind)
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("打开测试 SQLite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func copyTestDBFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

const fastBiteDelaySeconds = 0.5

func enableFastBites(t *testing.T, db *store.DB, srv *Server) {
	t.Helper()
	if err := db.TunableSet(t.Context(), "bite_delay_fixed", "0.5", "test"); err != nil {
		t.Fatalf("设置快速咬钩: %v", err)
	}
	srv.tunMu.Lock()
	srv.tunCache = map[string]float64{"bite_delay_fixed": fastBiteDelaySeconds}
	srv.tunAt = time.Now()
	srv.tunMu.Unlock()
}

func backdateCastForFastBite(t *testing.T, srv *Server, uid int64) {
	t.Helper()
	st := srv.stateFor(uid)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.CastTs = time.Now().Add(-13 * time.Second)
	if st.FallSeen && !st.FallTs.IsZero() {
		st.FallTs = st.CastTs
	}
	st.RigSettled = true
}
