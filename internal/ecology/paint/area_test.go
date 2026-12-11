package paint

import (
	"math"
	"testing"
)

// 本文件锁定 area.go 的几何口径：Shape 显式语义、整数米直方图、
// deep 活动区过滤与重叠热点并集采样。

func TestAreaHotspotHitShapes(t *testing.T) {
	round := FixedPoint{X: 10, Z: 10, Radius: 5, Shape: "round"}
	if !HotspotHit(round, 15, 10) {
		t.Fatal("round 圆边界应命中")
	}
	if HotspotHit(round, 15.01, 10) {
		t.Fatal("round 圆外不应命中")
	}
	if HotspotHit(round, 14.9, 14.9) {
		t.Fatal("round 不应命中方块角")
	}

	lure := FixedPoint{X: 10, Z: 10, Radius: 5, Shape: "lure"}
	if !HotspotHit(lure, 14.9, 14.9) {
		t.Fatal("lure 方块角应命中")
	}
	if HotspotHit(lure, 15.1, 15.1) {
		t.Fatal("lure 方块外不应命中")
	}

	// 空 Shape 的契约是「按圆处理」，不在这里按钓法推断。
	empty := FixedPoint{X: 10, Z: 10, Radius: 5}
	if HotspotHit(empty, 14.9, 14.9) {
		t.Fatal("空 Shape 按圆：方块角不应命中")
	}
	if !HotspotHit(empty, 14.9, 10) {
		t.Fatal("空 Shape 按圆：圆内应命中")
	}
	if HotspotHit(FixedPoint{X: 10, Z: 10, Radius: 0}, 10, 10) {
		t.Fatal("半径 0 不覆盖任何点")
	}
}

func TestAreaHotspotNearestAndCount(t *testing.T) {
	pts := []FixedPoint{
		{X: 0, Z: 0, Radius: 10},
		{X: 8, Z: 0, Radius: 10},
	}
	if i := HotspotNearest(pts, 9, 0); i != 1 {
		t.Fatalf("重叠热点应取最近圆心: got %d, want 1", i)
	}
	if i := HotspotNearest(pts, 100, 0); i != -1 {
		t.Fatalf("未命中应返回 -1: got %d", i)
	}
	withSleep := []FixedPoint{
		{Radius: 5}, {Radius: 0}, {Radius: 5, Dormant: true}, {Radius: 5},
	}
	if got := ActiveHotspotCount(withSleep); got != 2 {
		t.Fatalf("ActiveHotspotCount: got %d, want 2", got)
	}
}

func TestAreaHotspotAreaAndUnion(t *testing.T) {
	lure := FixedPoint{X: 0, Z: 0, Radius: 5, Shape: "lure"}
	if got := HotspotArea(lure); math.Abs(got-100) > 1e-9 {
		t.Fatalf("lure 面积: got %v, want 100", got)
	}
	round := FixedPoint{X: 0, Z: 0, Radius: 5, Shape: "round"}
	wantRound := math.Pi * 25
	if got := HotspotArea(round); math.Abs(got-wantRound) > 1e-9 {
		t.Fatalf("round 面积: got %v, want %v", got, wantRound)
	}
	if got := HotspotArea(FixedPoint{X: 0, Z: 0, Radius: 5}); math.Abs(got-wantRound) > 1e-9 {
		t.Fatalf("空 Shape 应按圆算面积: got %v, want %v", got, wantRound)
	}

	// 两个半径 5、圆心距 5 的圆：解析并集 = 两圆面积 - 重叠面积。
	a := FixedPoint{X: 0, Z: 0, Radius: 5}
	b := FixedPoint{X: 5, Z: 0, Radius: 5}
	overlap := 2*25*math.Acos(0.5) - 0.5*5*math.Sqrt(4*25-25)
	analytic := 2*math.Pi*25 - overlap
	got := ActiveHotspotArea([]FixedPoint{a, b})
	if math.Abs(got-analytic) > 10 {
		t.Fatalf("重叠并集面积: got %v, want ~%v", got, analytic)
	}
	if again := ActiveHotspotArea([]FixedPoint{a, b}); again != got {
		t.Fatalf("缓存命中结果不一致: %v / %v", got, again)
	}
	if got := ActiveHotspotArea(nil); got != 0 {
		t.Fatalf("空热点并集面积应为 0: %v", got)
	}
}

func TestAreaUnionSampleCapFallback(t *testing.T) {
	// P2-3：包围盒采样格数超上限时退化为逐热点面积求和，避免跨度平方级采样。
	// 两点相距 (1000,1000)，半径 5 → 包围盒约 1010×1010 m，0.5m 格 ≈ 408 万格 > 400 万。
	far := []FixedPoint{
		{X: 0, Z: 0, Radius: 5, Shape: "round"},
		{X: 1000, Z: 1000, Radius: 5, Shape: "round"},
	}
	want := 2 * math.Pi * 25 // 相距远、无重叠，退化求和 = 两圆面积之和
	got := ActiveHotspotArea(far)
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("退化求和面积: got %v, want %v", got, want)
	}
	if again := ActiveHotspotArea(far); again != got {
		t.Fatalf("退化分支缓存不一致: %v / %v", got, again)
	}

	// 未超上限的重叠热点仍走精确采样（扣掉重叠），不能被退化逻辑误伤。
	near := []FixedPoint{
		{X: 0, Z: 0, Radius: 5, Shape: "round"},
		{X: 5, Z: 0, Radius: 5, Shape: "round"},
	}
	overlap := 2*25*math.Acos(0.5) - 0.5*5*math.Sqrt(4*25-25)
	analytic := 2*math.Pi*25 - overlap
	if gotNear := ActiveHotspotArea(near); math.Abs(gotNear-analytic) > 10 {
		t.Fatalf("精确采样分支被破坏: got %v, want ~%v", gotNear, analytic)
	}
}

func TestAreaDepthHistogramAndActivityCells(t *testing.T) {
	hist := BuildDepthHistogram([]WaterCell{
		{GX: 0, GZ: 0, Depth: 2},
		{GX: 1, GZ: 0, Depth: 2},
		{GX: 2, GZ: 0, Depth: 8},
		{GX: 3, GZ: 0, Depth: 0}, // 非水域
	})
	if got := hist.Total(); got != 3 {
		t.Fatalf("Total: got %d, want 3", got)
	}
	if got := hist.CellsInBand([][2]float64{{1, 3}}); got != 2 {
		t.Fatalf("CellsInBand: got %d, want 2", got)
	}
	// WaterCell.Depth 是整米，小数浅水带在面积路径没有对应格；判鱼路径另走浮点。
	if got := hist.CellsInBand([][2]float64{{0.05, 0.7}}); got != 0 {
		t.Fatalf("整米直方图不应命中小数浅水带: got %d", got)
	}
	if got := ActivityCells("area", hist, [][2]float64{{1, 3}}); got != 2 {
		t.Fatalf("area ActivityCells: got %d, want 2", got)
	}
	if got := ActivityCells("deep", hist, nil, 5); got != 1 {
		t.Fatalf("deep 应按 DeepMinM 过滤: got %d, want 1", got)
	}
	if got := ActivityCells("deep", hist, nil, 10); got != 0 {
		t.Fatalf("deep 阈值高于全部水深应为 0: got %d", got)
	}
	if got := ActivityCells("global", hist, nil); got != 3 {
		t.Fatalf("global 应取整图水域: got %d, want 3", got)
	}
	if got := ActivityArea("area", hist, [][2]float64{{1, 3}}); math.Abs(got-2*CellArea) > 1e-9 {
		t.Fatalf("ActivityArea: got %v, want %v", got, 2*CellArea)
	}
}
