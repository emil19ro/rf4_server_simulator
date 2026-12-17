package store

import (
	"context"
	"math"
	"testing"

	"rf4server/internal/ecology/paint"
)

// PR-4 存储口径：深度带与固定点几何在两条写路径上都不丢，判鱼/预算同源。

func TestPaintDepthBandsAndFixedPointsReadBack(t *testing.T) {
	db, ctx := openMigratedTestDB(t), context.Background()
	// 隔离 00117 内置数据：本用例只验证自己写入的行（ListAllFishPaint 是全表读）。
	if _, err := db.SQL.Exec(`DELETE FROM fish_paint`); err != nil {
		t.Fatal(err)
	}
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40, Color: "#fff", Enabled: true,
		DepthBands:  [][2]float64{{0.05, 5.0}},
		FixedPoints: []paint.FixedPoint{{X: 12.5, Z: 34.5, Radius: 5, Shape: "round"}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	for _, list := range []func() ([]FishPaint, error){
		func() ([]FishPaint, error) { return db.ListFishPaint(ctx, "lake") },
		func() ([]FishPaint, error) { return db.ListAllFishPaint(ctx) },
	} {
		rows, err := list()
		if err != nil || len(rows) != 1 {
			t.Fatalf("read rows=%d err=%v", len(rows), err)
		}
		if len(rows[0].DepthBands) != 1 || math.Abs(rows[0].DepthBands[0][0]-0.05) > 1e-9 {
			t.Fatalf("浮点深度带读回失败: %+v", rows[0].DepthBands)
		}
		if len(rows[0].FixedPoints) != 1 || rows[0].FixedPoints[0].X != 12.5 {
			t.Fatalf("固定点几何读回失败: %+v", rows[0].FixedPoints)
		}
	}
}

func TestSaveFishPaintKeepsDepthBandsAndFixedPoints(t *testing.T) {
	db, ctx := openMigratedTestDB(t), context.Background()
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40, Color: "#fff", Enabled: true,
		DepthBands:  [][2]float64{{0.05, 5.0}},
		FixedPoints: []paint.FixedPoint{{X: 12.5, Z: 34.5, Radius: 5, Shape: "round"}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	// 老调用方只带基础字段整行保存：未携带的带/几何必须从旧行回填。
	partial := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 41, Color: "#fff", Enabled: true}
	if err := db.SaveFishPaint(ctx, &partial, "test"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListFishPaint(ctx, "lake")
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	if rows[0].Weight != 41 || len(rows[0].DepthBands) != 1 || len(rows[0].FixedPoints) != 1 {
		t.Fatalf("upsert 未保留旧列: %+v", rows[0])
	}
}

func TestFishPaintLegacyPointRoundTrip(t *testing.T) {
	db, ctx := openMigratedTestDB(t), t.Context()
	p := FishPaint{Loc: "lake", FishKey: "carp", Mode: "global", Weight: 20}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	// 模拟旧库中两列都只有格号与显式零坐标的混合数据。
	const raw = `[{"gx":-2,"gz":5,"z":0,"radius":350.06,"shape":"lure","source":" legacy "}]`
	if _, err := db.SQL.Exec(`UPDATE fish_paint SET zone_fixed_points_json=?, zone_shared_points_json=? WHERE loc=? AND fish_key=?`, raw, raw, p.Loc, p.FishKey); err != nil {
		t.Fatal(err)
	}
	want := paint.FixedPoint{X: -12, GX: -2, ZPresent: true, Radius: 350.1, Shape: "lure", Source: "legacy"}
	for pass := 1; pass <= 2; pass++ {
		rows, err := db.ListFishPaint(ctx, p.Loc)
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows=%d err=%v", len(rows), err)
		}
		got := rows[0]
		shared := want
		shared.Source = "group_shared"
		if len(got.FixedPoints) != 1 || got.FixedPoints[0] != want || len(got.SharedPoints) != 1 || got.SharedPoints[0] != shared {
			t.Fatalf("pass %d fixed=%+v shared=%+v", pass, got.FixedPoints, got.SharedPoints)
		}
		if pass == 1 {
			if err := db.SaveFishPaint(ctx, &got, "test"); err != nil {
				t.Fatal(err)
			}
			want.XPresent = true // 重新保存后 JSON 显式包含回推的 x。
		}
	}
}
