package store

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"rf4server/internal/ecology/paint"
)

// PR-4 存储口径：深度带与固定点几何在两条写路径上都不丢，判鱼/预算同源。

func openPaintCompatDB(t *testing.T, name string) (*DB, context.Context) {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	return db, context.Background()
}

func TestPaintDepthBandsAndFixedPointsReadBack(t *testing.T) {
	db, ctx := openPaintCompatDB(t, "compat-read.db")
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
	db, ctx := openPaintCompatDB(t, "compat-upsert.db")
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
