package store

import (
	"context"
	"path/filepath"
	"testing"
)

// TestSaveFishPaintEmptyZoneCellsKeepsLegacy 锁定审核 P1-1：
// PR-3 单独合入窗口里导入包可能不带 zone_cells（空串），upsert 必须保留库内旧格，
// 不能因 excluded.zone_cells_json=” 把已有热点涂格清空。
func TestSaveFishPaintEmptyZoneCellsKeepsLegacy(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "zone-cells-upsert.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// 第一次存一条带 zone_cells 的鱼。
	first := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40,
		Color: "#fff", Enabled: true, ZoneCells: [][2]int{{10, 20}, {11, 21}},
		DepthBands: [][2]float64{{0.05, 5.0}}}
	// store 包内 FishPaint 是 FishPaint 的别名（见 repos_fish_paint.go）。
	if err := db.SaveFishPaint(ctx, &first, "test"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListFishPaint(ctx, "lake")
	if err != nil || len(rows) != 1 || len(rows[0].ZoneCells) != 2 {
		t.Fatalf("初次写入 zone_cells 读回异常: rows=%+v err=%v", rows, err)
	}

	// 第二次用空 zone_cells upsert 同键记录：库内旧格必须保留。
	second := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 45,
		Color: "#fff", Enabled: true, ZoneCells: nil,
		DepthBands: [][2]float64{{0.05, 5.0}}}
	if err := db.SaveFishPaint(ctx, &second, "test"); err != nil {
		t.Fatal(err)
	}
	rows, err = db.ListFishPaint(ctx, "lake")
	if err != nil || len(rows) != 1 {
		t.Fatalf("二次写入读回异常: rows=%+v err=%v", rows, err)
	}
	if len(rows[0].ZoneCells) != 2 {
		t.Fatalf("空 zone_cells upsert 不应清空库内旧格，期望 2 格，实得 %+v", rows[0].ZoneCells)
	}
}
