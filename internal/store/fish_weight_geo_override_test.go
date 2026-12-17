package store

import (
	"context"
	"math"
	"testing"
)

// 生态编辑器预设权重以服务器鱼种权重表为真源，旧预设表与静态值只在缺行时兜底。
func TestFishPaintPresetsUseServerWeightTable(t *testing.T) {
	db := openStaticTestDB(t)
	ctx := context.Background()
	const loc, fishKey = "克马羚诺也湖", "carp"
	if _, err := db.SQL.ExecContext(ctx,
		`UPDATE fish_weight_override SET weight=42, enabled=1, updated_by='test' WHERE loc=? AND fish_key=?`, loc, fishKey); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.ExecContext(ctx,
		`UPDATE brush_weight_preset SET weight=99 WHERE loc=? AND fish_key=?`, loc, fishKey); err != nil {
		t.Fatal(err)
	}
	if got := db.FishPaintPresets(ctx, loc)[fishKey]; got != 42 {
		t.Fatalf("预设权重=%d，期望服务器覆盖表 42（不是预设表 99）", got)
	}
	if got, ok := db.FishPaintPresetWeight(ctx, loc, fishKey); !ok || got != 42 {
		t.Fatalf("单鱼预设权重=%d/%v，期望 42/true", got, ok)
	}
}

// 鱼种页与生态编辑器互相生效，且都不回写静态渔获数。
func TestFishWeightOverrideAndPaintSyncBothWays(t *testing.T) {
	db := openStaticTestDB(t)
	ctx := context.Background()
	const loc, fishKey = "克马羚诺也湖", "carp"
	if _, err := db.SQL.ExecContext(ctx,
		`UPDATE fish_weight_override SET weight=17, enabled=1 WHERE loc=? AND fish_key=?`, loc, fishKey); err != nil {
		t.Fatal(err)
	}
	var staticBefore float64
	if err := db.SQL.QueryRowContext(ctx, `SELECT catches FROM loc_fish WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&staticBefore); err != nil {
		t.Fatal(err)
	}

	// 鱼种页保存人工覆盖 → 生态编辑器基础权重跟着变。
	cfg, err := db.GetAdminFishConfig(ctx, loc)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Fish {
		if cfg.Fish[i].FishKey == fishKey {
			cfg.Fish[i].Weight = 23
		}
	}
	if err := db.SaveAdminFishConfig(ctx, FishConfigSave{Area: loc, Setting: cfg.Setting, Fish: cfg.Fish}, "test-admin"); err != nil {
		t.Fatal(err)
	}
	var paintWeight int
	if err := db.SQL.QueryRowContext(ctx, `SELECT weight FROM fish_paint WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&paintWeight); err != nil {
		t.Fatal(err)
	}
	if paintWeight != 23 {
		t.Fatalf("鱼种页改覆盖后生态权重=%d，期望 23", paintWeight)
	}

	// 生态编辑器改基础权重 → 鱼种页人工覆盖跟着变。
	p := &FishPaint{Loc: loc, FishKey: fishKey, Mode: "global", Weight: 31, Color: "#fff"}
	if err := db.SaveFishPaint(ctx, p, "test-admin"); err != nil {
		t.Fatal(err)
	}
	var override float64
	if err := db.SQL.QueryRowContext(ctx, `SELECT weight FROM fish_weight_override WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&override); err != nil {
		t.Fatal(err)
	}
	if override != 31 {
		t.Fatalf("生态编辑器改权重后人工覆盖=%v，期望 31", override)
	}

	// 上限按服务器静态值 100 收敛，且静态渔获数始终不动。
	if err := db.SaveAdminFishConfig(ctx, FishConfigSave{Area: loc, Setting: cfg.Setting,
		Fish: []FishConfigRow{{FishKey: fishKey, Weight: 150, Enabled: true}}}, "test-admin"); err != nil {
		t.Fatal(err)
	}
	if err := db.SQL.QueryRowContext(ctx, `SELECT weight FROM fish_weight_override WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&override); err != nil {
		t.Fatal(err)
	}
	if override != 150 {
		t.Fatalf("人工覆盖应保持原值 150: %v", override)
	}
	if err := db.SQL.QueryRowContext(ctx, `SELECT weight FROM fish_paint WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&paintWeight); err != nil {
		t.Fatal(err)
	}
	if paintWeight != 100 {
		t.Fatalf("生态权重未截到上限 100: %d", paintWeight)
	}
	var staticAfter float64
	if err := db.SQL.QueryRowContext(ctx, `SELECT catches FROM loc_fish WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&staticAfter); err != nil {
		t.Fatal(err)
	}
	if staticAfter != staticBefore {
		t.Fatalf("静态权重被逆流改写: %v -> %v", staticBefore, staticAfter)
	}
}

// 鱼种页「恢复默认」清掉人工覆盖后，生态基础权重必须回落到同一有效权重，
// 不能继续显示被清掉的旧覆盖值；静态渔获数仍然只作为兜底。
func TestResetAdminFishConfigSyncsPaintFallback(t *testing.T) {
	db := openStaticTestDB(t)
	ctx := context.Background()
	const loc, fishKey = "克马羚诺也湖", "carp"
	if _, err := db.SQL.ExecContext(ctx,
		`UPDATE fish_weight_override SET weight=42, enabled=1, updated_by='test' WHERE loc=? AND fish_key=?`,
		loc, fishKey); err != nil {
		t.Fatal(err)
	}
	p := &FishPaint{Loc: loc, FishKey: fishKey, Mode: "global", Weight: 42, Color: "#fff"}
	if err := db.SaveFishPaint(ctx, p, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.ResetAdminFishConfig(ctx, loc); err != nil {
		t.Fatal(err)
	}
	var effective float64
	if err := db.SQL.QueryRowContext(ctx, `
		SELECT COALESCE(
			(SELECT weight FROM fish_weight_override WHERE loc=? AND fish_key=?),
			(SELECT weight FROM fish_weight_base WHERE loc=? AND fish_key=?),
			(SELECT catches FROM loc_fish WHERE loc=? AND fish_key=?))`,
		loc, fishKey, loc, fishKey, loc, fishKey).Scan(&effective); err != nil {
		t.Fatal(err)
	}
	want := int(math.Round(effective))
	if want < 1 {
		want = 1
	}
	if want > 100 {
		want = 100
	}
	var got int
	if err := db.SQL.QueryRowContext(ctx,
		`SELECT weight FROM fish_paint WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("重置后生态权重=%d，期望回落到有效权重 %d", got, want)
	}
}

// 整图导入生态配置时，每行基础权重必须同步回服务器人工覆盖表。
func TestReplaceFishPaintLocSyncsServerWeightTable(t *testing.T) {
	db := openStaticTestDB(t)
	ctx := context.Background()
	const loc, fishKey = "geo-import-loc", "carp"
	rows := []FishPaint{{
		Loc: loc, FishKey: fishKey, Mode: "global", Weight: 37, Color: "#fff", Enabled: true,
	}}
	if err := db.ReplaceFishPaintLoc(ctx, loc, rows, nil, "test-import"); err != nil {
		t.Fatal(err)
	}
	var got float64
	if err := db.SQL.QueryRowContext(ctx,
		`SELECT weight FROM fish_weight_override WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != 37 {
		t.Fatalf("整图导入后人工覆盖=%v，期望 37", got)
	}
}

// 没有生态配置行但有 fish_config_all 倍率行时，自动倍率仍按服务器人工覆盖权重重算。
// 这是「接线参数来源为鱼种权重表」在缺 paint 行场景下的回归锁。
func TestFishActiveBoostUsesOverrideWhenPaintMissing(t *testing.T) {
	db := openStaticTestDB(t)
	ctx := context.Background()
	const loc, fishKey = "geo-boost-loc", "carp"
	if _, err := db.SQL.ExecContext(ctx, `
		INSERT INTO fish_weight_override(loc,fish_key,weight,enabled,updated_by,updated_ts)
		VALUES(?,?,5,1,'test',0)`, loc, fishKey); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.ExecContext(ctx, `
		INSERT INTO fish_active_boost(loc,fish_key,boost,rarity_class,source,updated_ts)
		VALUES(?,?,9,4,'fish_config_all_test',0)`, loc, fishKey); err != nil {
		t.Fatal(err)
	}
	_, rarity, source, found := db.FishActiveBoostInfoFor(ctx, loc, fishKey)
	if !found {
		t.Fatal("自动倍率行未被读取")
	}
	if rarity != 1 {
		t.Fatalf("按人工覆盖权重 5 重算档位=%d，期望 1", rarity)
	}
	if source != "fish_config_all_test" {
		t.Fatalf("倍率来源被改写为 %q", source)
	}
}

// CSV 未列出的鱼（北顿涅茨河 bs_salmon）保留原覆盖值；迁移后生态基础权重仍须与之一致，
// 不能因为不在 CSV 里就继续显示 00117 内置的旧权重。
func TestGeoWeightMigrationSyncsNonCsvFish(t *testing.T) {
	db := openStaticTestDB(t)
	ctx := context.Background()
	var overrideWeight float64
	var paintWeight int
	if err := db.SQL.QueryRowContext(ctx, `
		SELECT o.weight, p.weight
		  FROM fish_weight_override o
		  JOIN fish_paint p ON p.loc=o.loc AND p.fish_key=o.fish_key
		 WHERE o.loc='北顿涅茨河' AND o.fish_key='bs_salmon'`).Scan(&overrideWeight, &paintWeight); err != nil {
		t.Fatal(err)
	}
	want := fishPresetWeightValue(overrideWeight)
	if paintWeight != want {
		t.Fatalf("非 CSV 鱼生态权重=%d，期望按保留覆盖值 %v 收敛为 %d", paintWeight, overrideWeight, want)
	}
}
