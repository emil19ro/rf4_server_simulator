package store

import (
	"context"
	"path/filepath"
	"testing"
)

// 锁定存储兼容口径：新列可读、涂格优先判定不清深度带、老库读→存零变化。

func TestPaintCompatDepthBandsReadBack(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "compat-read.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// 新库 area 鱼：涂格空、深度带有浮点值。
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40,
		Color: "#fff", DeepMinM: 8, Enabled: true,
		DepthBands: [][2]float64{{0.05, 5.0}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	for _, list := range []func() ([]FishPaint, error){
		func() ([]FishPaint, error) { return db.ListFishPaint(ctx, "lake") },
		func() ([]FishPaint, error) { return db.ListAllFishPaint(ctx) },
	} {
		rows, err := list()
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || len(rows[0].DepthBands) != 1 || rows[0].DepthBands[0][0] != 0.05 || rows[0].DepthBands[0][1] != 5.0 {
			t.Fatalf("深度带读回丢失: %+v", rows)
		}
	}
}

func TestPaintCompatWriteExclusiveKeepsBandsWhenFrontendOmits(t *testing.T) {
	// 旧前端保存时只回传空 cells、不带深度带：不能清空库里已有深度带。
	db, err := Open(filepath.Join(t.TempDir(), "compat-write.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40,
		Color: "#fff", DeepMinM: 8, Enabled: true,
		DepthBands: [][2]float64{{0.05, 5.0}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}

	// 模拟旧前端：从库读到 old 后只回传它认识的字段，深度带留空。
	rows, err := db.ListFishPaint(ctx, "lake")
	if err != nil {
		t.Fatal(err)
	}
	old := rows[0]
	frontend := FishPaint{Loc: old.Loc, FishKey: old.FishKey, Mode: old.Mode,
		Weight: 41, Color: old.Color, DeepMinM: old.DeepMinM, Enabled: true}
	if err := db.SaveFishPaint(ctx, &frontend, "test"); err != nil {
		t.Fatal(err)
	}
	rows, err = db.ListFishPaint(ctx, "lake")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0].DepthBands) != 1 || rows[0].DepthBands[0][1] != 5.0 {
		t.Fatalf("旧前端保存清空了深度带: %+v", rows)
	}
	if rows[0].Weight != 41 {
		t.Fatalf("权重未更新: %+v", rows[0])
	}
}

func TestPaintCompatLegacyCellKeepsBands(t *testing.T) {
	// 老编辑器涂一格 → 判定走涂格，但库里深度带必须留到 PR-4 统一清除。
	db, err := Open(filepath.Join(t.TempDir(), "compat-cell.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40,
		Color: "#fff", DeepMinM: 8, Enabled: true,
		DepthBands: [][2]float64{{0.05, 5.0}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	p.Cells = [][3]int{{3, 4, 17}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListFishPaint(ctx, "lake")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0].Cells) != 1 || len(rows[0].DepthBands) != 1 || rows[0].DepthBands[0][1] != 5.0 {
		t.Fatalf("涂格保存清空了深度带: %+v", rows)
	}
}

func TestPaintCompatLegacyReadSaveUnchanged(t *testing.T) {
	// 老库涂格鱼「读→存」逐格不变，深度带始终为空。
	db, err := Open(filepath.Join(t.TempDir(), "compat-legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := FishPaint{Loc: "lake", FishKey: "eel", Mode: "area", Weight: 30,
		Color: "#fff", DeepMinM: 8, Enabled: true,
		Cells: [][3]int{{1, 2, 17}, {3, 4, 25}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListFishPaint(ctx, "lake")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0].Cells) != 2 || len(rows[0].DepthBands) != 0 {
		t.Fatalf("老库读回异常: %+v", rows)
	}
	if err := db.SaveFishPaint(ctx, &rows[0], "test"); err != nil {
		t.Fatal(err)
	}
	rows2, err := db.ListFishPaint(ctx, "lake")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows2) != 1 || len(rows2[0].Cells) != 2 || rows2[0].Cells[0][2] != 17 || rows2[0].Cells[1][2] != 25 {
		t.Fatalf("老库读→存发生变化: %+v", rows2)
	}
}
