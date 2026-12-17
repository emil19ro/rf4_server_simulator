package seed

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"rf4server/internal/config"
	"rf4server/internal/store"
)

func geoWeightTestConfig(t *testing.T) *config.Config {
	t.Helper()
	return &config.Config{
		SQLite: config.SQLite{Path: filepath.Join(t.TempDir(), "geo.db")},
		Game:   config.Game{DefaultUserid: 1000001},
	}
}

func openGeoCheckDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func countRows(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// 新库首次 seed：静态名册导入后必须写入全部 602 行地理覆盖权重，并落初始化标记。
func TestEnsureImportsGeoWeightsAfterStaticSeed(t *testing.T) {
	cfg := geoWeightTestConfig(t)
	if _, err := Ensure(context.Background(), cfg, repoStaticPath(t), "", "", testLogger{}); err != nil {
		t.Fatal(err)
	}
	db := openGeoCheckDB(t, cfg.SQLite.Path)
	if got := countRows(t, db, `SELECT COUNT(*) FROM fish_weight_override WHERE updated_by='fish_config_all_geo_20261217'`); got != 602 {
		t.Fatalf("地理覆盖权重=%d，期望 602", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM fish_weight_geo_seed_state WHERE applied=1`); got != 1 {
		t.Fatalf("初始化标记=%d，期望 1", got)
	}
	if got := countRows(t, db,
		`SELECT COUNT(*) FROM fish_paint p JOIN fish_weight_override o
		   ON o.loc=p.loc AND o.fish_key=p.fish_key
		  WHERE p.weight <> MIN(100,MAX(1,CAST(ROUND(o.weight) AS INTEGER)))`); got != 0 {
		t.Fatalf("生态基础权重与覆盖表不一致 %d 行", got)
	}
}

// 名册还没就绪时跳过且不落标记；下一次带静态源调用要能补上，不会因为版本已登记而漏导。
func TestEnsureGeoWeightsRetriesUntilRosterReady(t *testing.T) {
	cfg := geoWeightTestConfig(t)
	if _, err := Ensure(context.Background(), cfg, "", "", "", testLogger{}); err != nil {
		t.Fatal(err)
	}
	db := openGeoCheckDB(t, cfg.SQLite.Path)
	if got := countRows(t, db, `SELECT COUNT(*) FROM fish_weight_geo_seed_state`); got != 0 {
		t.Fatalf("空名册时不应落标记，实际 %d", got)
	}
	if _, err := Ensure(context.Background(), cfg, repoStaticPath(t), "", "", testLogger{}); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM fish_weight_override WHERE updated_by='fish_config_all_geo_20261217'`); got != 602 {
		t.Fatalf("名册就绪后地理覆盖权重=%d，期望 602", got)
	}
}

// v130 老库带人工配置升级：迁移补齐标记表后由 Ensure 补导权重，
// 但手设基础值与手动档不能被全量重算覆盖。
func TestEnsureV130UpgradePreservesManualSettings(t *testing.T) {
	cfg := geoWeightTestConfig(t)
	db, err := store.Open(cfg.SQLite.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`
		DELETE FROM schema_migrations WHERE version=131;
		DROP TABLE fish_weight_geo_seed_state;
		INSERT INTO fish_active_boost(loc,fish_key,boost,rarity_class,source,rarity_override,boost_base_manual,updated_ts)
		VALUES('克马羚诺也湖','carp',9.99,4,'manual_test',4,1,0)
		ON CONFLICT(loc,fish_key) DO UPDATE SET
			boost=excluded.boost, rarity_class=excluded.rarity_class, source=excluded.source,
			rarity_override=excluded.rarity_override, boost_base_manual=excluded.boost_base_manual`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(context.Background(), cfg, repoStaticPath(t), "", "", testLogger{}); err != nil {
		t.Fatal(err)
	}
	check := openGeoCheckDB(t, cfg.SQLite.Path)
	if got := countRows(t, check, `SELECT COUNT(*) FROM fish_weight_override WHERE updated_by='fish_config_all_geo_20261217'`); got != 602 {
		t.Fatalf("老库升级后地理覆盖权重=%d，期望 602", got)
	}
	var boost float64
	var rarity, override, manual int
	if err := check.QueryRow(`SELECT boost,rarity_class,COALESCE(rarity_override,0),COALESCE(boost_base_manual,0)
		FROM fish_active_boost WHERE loc='克马羚诺也湖' AND fish_key='carp'`).Scan(&boost, &rarity, &override, &manual); err != nil {
		t.Fatal(err)
	}
	if boost != 9.99 || rarity != 4 || override != 4 || manual != 1 {
		t.Fatalf("手设配置被覆盖: boost=%v rarity=%d override=%d manual=%d", boost, rarity, override, manual)
	}
}
