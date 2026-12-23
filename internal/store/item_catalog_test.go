package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

type testItemCatalog struct {
	lookupErr error
	lookups   int
	batches   [][]int64
}

func (c *testItemCatalog) ByNumericID(_ context.Context, _ ItemQuery, owner, id int64) (*ItemDef, error) {
	c.lookups++
	if c.lookupErr != nil {
		return nil, c.lookupErr
	}
	return &ItemDef{NumericID: id, ItemID: fmt.Sprintf("player-%d", owner), Category: 27}, nil
}

func (c *testItemCatalog) ByItemID(ctx context.Context, q ItemQuery, owner int64, id string) (*ItemDef, error) {
	c.lookups++
	if c.lookupErr != nil {
		return nil, c.lookupErr
	}
	var numeric int64
	if err := q.QueryRowContext(ctx, "SELECT numeric_id FROM item WHERE uid=? AND item_id=?", owner, id).Scan(&numeric); err != nil {
		return nil, err
	}
	return &ItemDef{NumericID: numeric, ItemID: id}, nil
}

func (c *testItemCatalog) ForItem(ctx context.Context, q ItemQuery, owner int64, it *Item) (*ItemDef, error) {
	c.lookups++
	var source string
	if err := q.QueryRowContext(ctx, "SELECT source FROM test_origin WHERE guid=?", it.GUID).Scan(&source); err != nil {
		return nil, err
	}
	return &ItemDef{Origin: testItemOrigin(source), ItemID: it.ItemID, NumericID: owner}, nil
}

func (c *testItemCatalog) Categories(_ context.Context, _ ItemQuery, _ int64, ids []int64) (map[int64]int64, error) {
	c.batches = append(c.batches, slices.Clone(ids))
	// 故意返回静态命中和未请求的编号，仓储只能接收本批缺项。
	return map[int64]int64{1: 99, 2: 27, 501: 28, 900: 29}, nil
}

func (c *testItemCatalog) ListByCategory(ctx context.Context, q ItemQuery, owner, cat int64) ([]*ItemDef, error) {
	if err := q.QueryRowContext(ctx, "SELECT 1").Scan(new(int)); err != nil {
		return nil, err
	}
	return []*ItemDef{{NumericID: owner, ItemID: "extra", Category: cat}}, nil
}

func TestItemCatalogScopeAndStaticPriority(t *testing.T) {
	db := openMigratedTestDB(t)
	db.SQL.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := db.SQL.Exec("INSERT INTO item_def(numeric_id,item_id,category) VALUES(1,'native',3)"); err != nil {
		t.Fatal(err)
	}
	c := &testItemCatalog{}
	a, b := WithItemCatalog(ctx, 7, c), WithItemCatalog(ctx, 8, c)
	for _, lookup := range []func() (*ItemDef, error){
		func() (*ItemDef, error) { return db.GetItemDef(a, 1) },
		func() (*ItemDef, error) { return db.GetItemDefByItemID(a, "native") },
		func() (*ItemDef, error) { return db.GetItemDefForItem(a, &Item{NumericID: 1}) },
	} {
		if got, err := lookup(); err != nil || got.ItemID != "native" || got.Origin != nil || c.lookups != 0 {
			t.Fatalf("静态优先: %+v, %v, calls=%d", got, err, c.lookups)
		}
	}
	for _, masked := range []context.Context{ctx, WithItemCatalog(a, 0, c), WithItemCatalog(a, 7, nil)} {
		if _, err := db.GetItemDef(masked, 2); err != sql.ErrNoRows || ItemCatalogOwner(masked) != 0 {
			t.Fatalf("目录泄漏: %v", err)
		}
	}
	for scope, want := range map[context.Context]string{a: "player-7", b: "player-8"} {
		got, err := db.GetItemDef(scope, 2)
		if err != nil || got.ItemID != want {
			t.Fatalf("同号隔离: %+v, %v", got, err)
		}
	}
	ids := make([]int64, 501)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	cats, err := db.ItemDefCategories(a, ids)
	if err != nil || len(cats) != 3 || cats[1] != 3 || cats[2] != 27 || cats[501] != 28 ||
		len(c.batches) != 2 || !slices.Equal(c.batches[0], ids[1:500]) || !slices.Equal(c.batches[1], ids[500:]) {
		t.Fatalf("批量缺项: %v, %v / %v", cats, c.batches, err)
	}
	defs, err := db.ItemDefsByNumericIDs(a, []int64{1, 2, 2, 501, 900})
	if err != nil || len(defs) != 4 || defs[1].ItemID != "native" || defs[2].ItemID != "player-7" ||
		defs[501].ItemID != "player-7" || defs[900].ItemID != "player-7" {
		t.Fatalf("批量定义缺项或重复编号处理错误: %+v, %v", defs, err)
	}
	byID, err := db.ItemDefsByItemIDs(a, []string{"native", "native"})
	if err != nil || len(byID) != 1 || byID["native"].NumericID != 1 {
		t.Fatalf("按 systemID 批量定义错误: %+v, %v", byID, err)
	}
	list, err := db.ListItemDefsByCategory(a, 3)
	if err != nil || len(list) != 2 || list[0].ItemID != "native" || list[1].ItemID != "extra" {
		t.Fatalf("单连接列表: %+v, %v", list, err)
	}
	cancel()
	before := c.lookups
	if _, err := db.GetItemDef(a, 2); !errors.Is(err, context.Canceled) || c.lookups != before {
		t.Fatalf("静态读取错误被掩盖: %v", err)
	}
}

func TestItemDefsByIDBatches(t *testing.T) {
	db := openMigratedTestDB(t)
	db.SQL.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// 静态命中恰好跨越一批，第二批还要在同一条连接上查玩家目录。
	if _, err := db.SQL.ExecContext(ctx, `WITH RECURSIVE ids(n) AS (
		SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n < 501
	) INSERT INTO item_def(numeric_id,item_id,category)
	SELECT n,'base-'||n,3 FROM ids`); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertItem(ctx, &Item{GUID: "extra", UID: 7, NumericID: 902, ItemID: "local", Qty: 1, Container: "backpack"}); err != nil {
		t.Fatal(err)
	}
	c := &testItemCatalog{}
	ctx = WithItemCatalog(ctx, 7, c)
	var numbers []int64
	var names []string
	for i := 1; i <= 501; i++ {
		numbers = append(numbers, int64(i))
		names = append(names, fmt.Sprintf("base-%d", i))
	}
	defs, err := db.ItemDefsByNumericIDs(ctx, append(numbers, 0, 1, 0))
	if err != nil || len(defs) != 502 || defs[501] == nil || defs[0] == nil ||
		defs[501].ItemID != "base-501" || defs[0].ItemID != "player-7" || c.lookups != 1 {
		t.Fatalf("数字编号跨批或零值回退错误: n=%d lookups=%d err=%v", len(defs), c.lookups, err)
	}
	c.lookups = 0
	byName, err := db.ItemDefsByItemIDs(ctx, append(names, "", "local", "base-1", "local", "missing", "missing"))
	if err != nil || len(byName) != 502 || byName["base-501"] == nil || byName["local"] == nil ||
		byName["base-501"].NumericID != 501 || byName["local"].NumericID != 902 || c.lookups != 2 {
		t.Fatalf("字符串跨批、空值过滤或缺项回退错误: n=%d lookups=%d err=%v", len(byName), c.lookups, err)
	}
}

func TestItemDefsByIDErrors(t *testing.T) {
	db := openMigratedTestDB(t)
	if _, err := db.SQL.Exec("INSERT INTO item_def(numeric_id,item_id,category) VALUES(1,'native',3)"); err != nil {
		t.Fatal(err)
	}
	c := &testItemCatalog{lookupErr: errors.New("目录读取失败")}
	ctx, cancel := context.WithCancel(WithItemCatalog(t.Context(), 7, c))
	defer cancel()

	// 静态库已命中一项，目录异常仍应让整次查询失败，不能返回部分结果。
	if got, err := db.ItemDefsByNumericIDs(ctx, []int64{1, 2}); !errors.Is(err, c.lookupErr) || got != nil {
		t.Fatalf("数字编号目录异常: got=%v err=%v", got, err)
	}
	if got, err := db.ItemDefsByItemIDs(ctx, []string{"native", "other"}); !errors.Is(err, c.lookupErr) || got != nil {
		t.Fatalf("字符串目录异常: got=%v err=%v", got, err)
	}

	cancel()
	before := c.lookups
	if _, err := db.ItemDefsByNumericIDs(ctx, []int64{2}); !errors.Is(err, context.Canceled) {
		t.Fatalf("数字编号查询取消: %v", err)
	}
	if _, err := db.ItemDefsByItemIDs(ctx, []string{"other"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("字符串查询取消: %v", err)
	}
	// 空输入无需访问数据库，即使上下文已取消也返回可写的空 map。
	if got, err := db.ItemDefsByNumericIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("空数字列表: got=%v err=%v", got, err)
	}
	if got, err := db.ItemDefsByItemIDs(ctx, []string{""}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("空字符串: got=%v err=%v", got, err)
	}
	if c.lookups != before {
		t.Fatalf("取消后又查询了 %d 次玩家目录", c.lookups-before)
	}
}

type testItemOrigin string

func (o testItemOrigin) Record(ctx context.Context, tx SQLExecer, guid, _ string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO test_origin VALUES(?,?)", guid, string(o))
	return err
}

func (o testItemOrigin) CanMerge(context.Context, ItemQuery, string) (bool, error) {
	return false, nil
}

func TestItemOriginUsesCallerTransaction(t *testing.T) {
	db := openMigratedTestDB(t)
	db.SQL.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ctx = WithItemCatalog(ctx, 7, &testItemCatalog{})
	if _, err := db.SQL.Exec(`CREATE TABLE test_origin(guid TEXT PRIMARY KEY, source TEXT CHECK(source!='invalid'));
		CREATE TRIGGER skip_item BEFORE INSERT ON item WHEN NEW.guid='skip' BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	it := &Item{GUID: "old", UID: 7, NumericID: 81, ItemID: "bait", Qty: 4, Container: "backpack", Origin: testItemOrigin("invalid")}
	if err := db.InsertItem(ctx, it); err == nil {
		t.Fatal("来源写入失败时仍提交了物品")
	}
	it.GUID, it.Origin = "skip", testItemOrigin("pack-a")
	if err := db.InsertItem(ctx, it); err == nil {
		t.Fatal("物品行被跳过时仍记录了来源")
	}
	assertCount(t, db, "SELECT count(*) FROM item", 0)
	assertCount(t, db, "SELECT count(*) FROM test_origin", 0)
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	it.GUID = "old"
	if err := InsertItemTx(ctx, tx, it); err != nil {
		t.Fatal(err)
	}
	if def, err := LookupItemDefByItemID(ctx, tx, "bait"); err != nil || def.NumericID != 81 {
		t.Fatalf("未读到未提交的物品: %+v, %v", def, err)
	}
	for _, owner := range []int64{7, 8} {
		want := int64(7)
		if owner != it.UID {
			want = 0
		}
		def, err := LookupItemDefForItem(WithItemCatalog(ctx, owner, &testItemCatalog{}), tx, it)
		if err != nil || def.Origin != it.Origin || def.NumericID != want {
			t.Fatalf("原始来源或目录归属错误: %+v, %v", def, err)
		}
	}
	child := &Item{GUID: "child", ItemID: "bait", NumericID: 81, UID: 7, Container: "rig", Qty: 1}
	if err := InheritItemOriginTx(ctx, tx, it, child); err != nil || child.Origin != it.Origin {
		t.Fatalf("子件来源: %+v, %v", child, err)
	}
	if err := InsertItemTx(ctx, tx, child); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertCount(t, db, "SELECT count(*) FROM item", 0)
	assertCount(t, db, "SELECT count(*) FROM test_origin", 0)
}
