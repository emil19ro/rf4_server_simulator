package store

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"testing"

	"rf4server/internal/ecology/paint"
)

// 锁定 PR-1~PR-3 期间「老前端看不见的新列」在两条写入路径上都不得丢失。

const (
	legacyFixedPoints = `[{"gx":1,"gz":2,"active":true,"x":12.5,"z":34.5,"radius":5,"shape":"round"}]`
	legacyDepthBands  = `[[0.05,5.0]]`
	legacySharedPoint = `[{"gx":2,"gz":3,"active":true,"x":20,"z":30,"radius":4,"shape":"round"}]`
)

func openLegacyCompatDB(t *testing.T, name string) (*DB, context.Context) {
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

func seedLegacyInvisibleCols(t *testing.T, db *DB, ctx context.Context) {
	t.Helper()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO fish_paint
		(loc,fish_key,mode,weight,color,deep_min_m,cells_json,enabled,updated_ts,updated_by,
		 group_name,zone_mode,zone_points_json,zone_enabled,zone_cells_json,
		 zone_fixed_points_json,zone_depth_bands_json,zone_pref_depth,zone_shared_points_json)
		VALUES('lake','bream','area',40,'#fff',8,'',1,0,'test','','random','',1,'',?,?,?,?)`,
		legacyFixedPoints, legacyDepthBands, 3.25, legacySharedPoint)
	if err != nil {
		t.Fatal(err)
	}
}

func assertLegacyInvisibleCols(t *testing.T, db *DB, ctx context.Context, tag string) {
	t.Helper()
	var fixed, bands, shared string
	var pref float64
	err := db.SQL.QueryRowContext(ctx, `SELECT COALESCE(zone_fixed_points_json,''),
		COALESCE(zone_depth_bands_json,''),COALESCE(zone_shared_points_json,''),zone_pref_depth
		  FROM fish_paint WHERE loc='lake' AND fish_key='bream'`).Scan(&fixed, &bands, &shared, &pref)
	if err != nil {
		t.Fatal(err)
	}
	// 归一会重算派生 gx/gz、给共享点补 source 标记、整理 JSON 字段顺序，
	// 因此按几何语义比较，而不是整串相等——只要点的世界坐标/半径还在就不算丢。
	assertPointCountAndFirst := func(gotJSON, wantJSON, label string) {
		t.Helper()
		var got, want []paint.FixedPoint
		if err := json.Unmarshal([]byte(gotJSON), &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Errorf("%s: %s 数量: got %d want %d", tag, label, len(got), len(want))
			return
		}
		for i := range want {
			if math.Abs(got[i].X-want[i].X) > 1e-6 || math.Abs(got[i].Z-want[i].Z) > 1e-6 ||
				math.Abs(got[i].Radius-want[i].Radius) > 1e-6 {
				t.Errorf("%s: %s[%d] 几何被改: got %+v want %+v", tag, label, i, got[i], want[i])
				break
			}
		}
	}
	assertPointCountAndFirst(fixed, legacyFixedPoints, "固定点")
	assertPointCountAndFirst(shared, legacySharedPoint, "同科共享点")
	// 厘米精度归一会把 5.0 写成 5，按数值比，避免把格式化误判成数据丢失。
	var gotBands, wantBands [][2]float64
	if err := json.Unmarshal([]byte(bands), &gotBands); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(legacyDepthBands), &wantBands); err != nil {
		t.Fatal(err)
	}
	if len(gotBands) != len(wantBands) {
		t.Errorf("%s: 深度带被清: got %s want %s", tag, bands, legacyDepthBands)
	} else {
		for i := range wantBands {
			if gotBands[i] != wantBands[i] {
				t.Errorf("%s: 深度带被改: got %s want %s", tag, bands, legacyDepthBands)
				break
			}
		}
	}
	if pref != 3.25 {
		t.Errorf("%s: 偏爱水深被清: got %v want 3.25", tag, pref)
	}
}

func TestReplaceFishPaintLocKeepsLegacyInvisibleCols(t *testing.T) {
	db, ctx := openLegacyCompatDB(t, "replace-legacy-cols.db")
	seedLegacyInvisibleCols(t, db, ctx)

	// 老前端导出的整图 JSON：rows 里只有它认识的字段，四列新字段一个都没有。
	rows := []FishPaint{{
		Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40, Color: "#fff",
		DeepMinM: 8, Enabled: true, Cells: [][3]int{{1, 2, 40}},
	}}
	if err := db.ReplaceFishPaintLoc(ctx, "lake", rows, nil, "test"); err != nil {
		t.Fatal(err)
	}
	assertLegacyInvisibleCols(t, db, ctx, "整图导入")
}

func TestSaveFishPaintWritesInvisibleCols(t *testing.T) {
	// P2-1：单条保存必须能把固定点/共享点/偏爱水深真正写进库（此前 INSERT 只有 16 列）。
	db, ctx := openLegacyCompatDB(t, "save-invisible-cols.db")
	fp := paint.FixedPoint{X: 12.5, Z: 34.5, GX: 1, GZ: 4, Radius: 5, Shape: "round", Active: true}
	shared := paint.FixedPoint{X: 20, Z: 30, GX: 2, GZ: 3, Radius: 4, Shape: "round", Active: true}
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40, Color: "#fff",
		DeepMinM: 8, Enabled: true, Cells: [][3]int{{1, 2, 40}},
		FixedPoints: []paint.FixedPoint{fp}, SharedPoints: []paint.FixedPoint{shared},
		DepthBands: [][2]float64{{0.05, 5.0}}, PrefDepth: 3.25}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	assertLegacyInvisibleCols(t, db, ctx, "单条保存新列落库")
}

func TestSaveFishPaintMissingInvisibleColsBackfill(t *testing.T) {
	// P2-1 回填：老前端读到一条带四列数据的鱼，保存时不带这些字段，四列必须原样保留。
	db, ctx := openLegacyCompatDB(t, "save-backfill-cols.db")
	seedLegacyInvisibleCols(t, db, ctx)

	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 41, Color: "#fff",
		DeepMinM: 8, Enabled: true, Cells: [][3]int{{3, 4, 17}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	assertLegacyInvisibleCols(t, db, ctx, "单条保存缺失回填")
}

func TestSaveFishPaintLegacyCellKeepsDepthBands(t *testing.T) {
	db, ctx := openLegacyCompatDB(t, "save-legacy-cell.db")
	seedLegacyInvisibleCols(t, db, ctx)

	// 老编辑器读到这条鱼后补涂一格：cells 非空，前端不带深度带/固定点/偏爱水深。
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40, Color: "#fff",
		DeepMinM: 8, Enabled: true, Cells: [][3]int{{3, 4, 17}}}
	if err := db.SaveFishPaint(ctx, &p, "test"); err != nil {
		t.Fatal(err)
	}
	assertLegacyInvisibleCols(t, db, ctx, "老编辑器涂格保存")

	// 判定优先级仍是涂格优先，保留 bands 不能改变读侧口径。
	rows, err := db.ListFishPaint(ctx, "lake")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0].Cells) != 1 || len(rows[0].DepthBands) != 1 {
		t.Fatalf("涂格优先应保留双源: %+v", rows)
	}
	if got := paint.WeightAt(rows[0], 3*paint.CellM+1, 4*paint.CellM+1, true, false, 0); got != 17 {
		t.Fatalf("涂格优先判定被破坏: %v", got)
	}
}
