package paint

import (
	"math"
	"testing"
)

// TestDormancyBudgetUsesDeepMinM 锁定审核第 2 条：deep 鱼休眠预算必须按逐鱼
// deep_min_m 统计活动区，否则阈值 >8 时活动区被高估、超额热点不休眠。
func TestDormancyBudgetUsesDeepMinM(t *testing.T) {
	cells := []WaterCell{{GX: 0, GZ: 0, Depth: 10}, {GX: 1, GZ: 1, Depth: 16}}
	hot := FixedPoint{X: 1, Z: 1, Radius: 5, Shape: "round", Active: true}
	// 阈值 15：只有水深 16 的格算活动区（64 m²），热点面积 π·25≈78.5 > 64 → 休眠。
	deep15 := &FishPaint{Mode: "deep", DeepMinM: 15, ZoneEnabled: true,
		FixedPoints: []FixedPoint{hot}}
	if got := normalizeHotspotDormancy(deep15, cells, 1); len(got) != 1 {
		t.Fatalf("deep_min_m=15 应休眠 1 个超额热点，实得 %d", len(got))
	}
	if !deep15.FixedPoints[0].Dormant {
		t.Fatal("deep_min_m=15 超额热点应被置休眠")
	}
	// 同配置阈值 8：两格都算活动区（128 m²），78.5 < 128 → 不休眠。
	deep8 := &FishPaint{Mode: "deep", DeepMinM: 8, ZoneEnabled: true,
		FixedPoints: []FixedPoint{hot}}
	if got := normalizeHotspotDormancy(deep8, cells, 1); len(got) != 0 {
		t.Fatalf("deep_min_m=8 不应休眠，实得 %d", len(got))
	}
}

// TestWeightAtActivitySourceBand 锁定 L0 开关：band 只看深度带、忽略涂格；
// 默认（auto）保持涂格优先的兼容行为。
func TestWeightAtActivitySourceBand(t *testing.T) {
	p := FishPaint{Enabled: true, Mode: "area", Weight: 40, DeepMinM: 8,
		Cells:      [][3]int{{0, 0, 17}}, // 涂格权重 17
		DepthBands: [][2]float64{{0, 5}}, // 深度带在场
	}
	// auto：涂格优先 → 命中涂格权重 17。
	if got := WeightAt(p, 0.5, 0.5, true, true, 3); got != 17 {
		t.Fatalf("auto 应走涂格权重 17，实得 %v", got)
	}
	// band：忽略涂格，落点水深 3 在带内 → 权重 40。
	p.ActivitySource = ActivitySourceBand
	if got := WeightAt(p, 0.5, 0.5, true, true, 3); got != 40 {
		t.Fatalf("band 应走深度带权重 40，实得 %v", got)
	}
	// band：水深 6 超出深度带 → 不出。
	if got := WeightAt(p, 0.5, 0.5, true, true, 6); got != 0 {
		t.Fatalf("band 带外应返回 0，实得 %v", got)
	}
}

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
