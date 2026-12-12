package store

import (
	"context"
	"path/filepath"
	"testing"

	"rf4server/internal/ecology/paint"
)

// TestFixedPointsEndToEnd 锁定审核第 1 条：读路径整行读能拿到库内固定点/共享点，
// 显式提供的空数组能真正清空（FixedPointsProvided），同科临时点写入后可读回。
// 全部走真实 store，不用 fake Deps——fake 返回 nil 会掩盖 SELECT 漏列。
func TestFixedPointsEndToEnd(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fixedpoints-e2e.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.SQL.Close()
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// 一条 area 鱼，带两个自身热点（有真实 x/z/radius）。
	p := FishPaint{Loc: "lake", FishKey: "carp", Mode: "area", Weight: 20,
		Color: "#fff", Enabled: true, ZoneEnabled: true,
		DepthBands: [][2]float64{{0, 10}},
		FixedPoints: []paint.FixedPoint{
			{X: 100, Z: 100, Radius: 8, Shape: "round", Active: true, Source: "manual"},
			{X: 200, Z: 200, Radius: 8, Shape: "round", Active: true, Source: "manual"},
		},
	}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}

	// 读：必须拿到两个自身热点。
	rows, err := db.ListFishPaint(ctx, "lake")
	if err != nil || len(rows) != 1 || len(rows[0].FixedPoints) != 2 {
		t.Fatalf("ListFishPaint 读固定点失败: rows=%d pts=%v err=%v",
			len(rows), len(rows[0].FixedPoints), err)
	}
	all, err := db.ListAllFishPaint(ctx)
	if err != nil || len(all) != 1 || len(all[0].FixedPoints) != 2 {
		t.Fatalf("ListAllFishPaint 读固定点失败: rows=%d pts=%v err=%v",
			len(all), len(all[0].FixedPoints), err)
	}

	// 同科重算的产物（临时热点）写入后必须可读回。
	shared := []paint.FixedPoint{{X: 100, Z: 100, Radius: 8, Shape: "round", Active: true, Source: "group_shared"}}
	if err := db.SetFishPaintSharedPoints(ctx, "lake", "carp", shared, "test"); err != nil {
		t.Fatal(err)
	}
	rows, _ = db.ListFishPaint(ctx, "lake")
	if len(rows[0].SharedPoints) != 1 {
		t.Fatalf("同科临时热点读回失败: %v", rows[0].SharedPoints)
	}

	// 写：显式提供固定点字段 + 空数组 = 清空，不能被 reconcileInvisibleCols 回填。
	empty := FishPaint{Loc: "lake", FishKey: "carp", Mode: "area", Weight: 20,
		Color: "#fff", Enabled: true, ZoneEnabled: true,
		DepthBands: [][2]float64{{0, 10}}, FixedPointsProvided: true,
	}
	if err := db.SaveFishPaint(ctx, &empty, "test"); err != nil {
		t.Fatal(err)
	}
	rows, _ = db.ListFishPaint(ctx, "lake")
	if len(rows[0].FixedPoints) != 0 {
		t.Fatalf("显式空数组应清空自身热点，实得 %v", rows[0].FixedPoints)
	}
	// 显式提供空数组同样清空同科临时点（recomputeGroupShared 移出科组时走这条）。
	intent := FishPaint{Loc: "lake", FishKey: "carp", Mode: "area", Weight: 20,
		Color: "#fff", Enabled: true, ZoneEnabled: true,
		DepthBands: [][2]float64{{0, 10}}, FixedPointsProvided: true}
	if err := db.SaveFishPaint(ctx, &intent, "test"); err != nil {
		t.Fatal(err)
	}
	rows, _ = db.ListFishPaint(ctx, "lake")
	if len(rows[0].SharedPoints) != 0 {
		t.Fatalf("显式空数组应清空同科临时点，实得 %v", rows[0].SharedPoints)
	}
}

// TestActivitySourceTunable 锁定 L0 开关：store 读路径按 tunable 给 ActivitySource
// 赋值；默认（缺种子/auto）为 auto，切到 band 后 WeightAt 走纯深度带口径。
func TestActivitySourceTunable(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "activity-source.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.SQL.Close()
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 30,
		Color: "#fff", Enabled: true, DepthBands: [][2]float64{{0, 5}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	rows, _ := db.ListFishPaint(ctx, "lake")
	if rows[0].ActivitySource != paint.ActivitySourceAuto {
		t.Fatalf("默认应为 auto，实得 %q", rows[0].ActivitySource)
	}
	if err := db.TunableSet(ctx, paint.FishPaintActivitySourceKey, paint.ActivitySourceBand, "test"); err != nil {
		t.Fatal(err)
	}
	rows, _ = db.ListFishPaint(ctx, "lake")
	if rows[0].ActivitySource != paint.ActivitySourceBand {
		t.Fatalf("切 band 后应为 band，实得 %q", rows[0].ActivitySource)
	}
}
