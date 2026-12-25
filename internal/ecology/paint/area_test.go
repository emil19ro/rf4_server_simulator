package paint

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestDormancyBudgetUsesDepthBands 锁定预算分母口径：区域鱼活动区只由深度带
// 覆盖的水域格决定；带变窄到只剩一格时，超额热点必须休眠。
func TestDormancyBudgetUsesDepthBands(t *testing.T) {
	cells := []WaterCell{{GX: 0, GZ: 0, Depth: 2}, {GX: 1, GZ: 1, Depth: 4}, {GX: 2, GZ: 2, Depth: 10}}
	// 带 [0,5] → 2 格 = 128 m²，热点 π·25≈78.5 → 不休眠。
	wide := &FishPaint{Mode: "area", ZoneEnabled: true, Weight: 30,
		DepthBands:  [][2]float64{{0, 5}},
		FixedPoints: []FixedPoint{{X: 1, Z: 1, Radius: 5, Shape: "round", Active: true}}}
	if got := normalizeHotspotDormancy(wide, cells, 1); len(got) != 0 {
		t.Fatalf("宽活动带不应休眠，实得 %d", len(got))
	}
	// 带 [0,3] → 1 格 = 64 m² < 78.5 → 休眠。
	narrow := &FishPaint{Mode: "area", ZoneEnabled: true, Weight: 30,
		DepthBands:  [][2]float64{{0, 3}},
		FixedPoints: []FixedPoint{{X: 1, Z: 1, Radius: 5, Shape: "round", Active: true}}}
	if got := normalizeHotspotDormancy(narrow, cells, 1); len(got) != 1 {
		t.Fatalf("窄活动带应休眠 1 个超额热点，实得 %d", len(got))
	}
	if !narrow.FixedPoints[0].Dormant {
		t.Fatal("超额热点应被置休眠")
	}
}

// TestFishActivityAreaFollowsWeightAt 锁定预算分母与判鱼同源：
// area 只看带内水域格，空带返回 0；global 取全图水域格。
func TestFishActivityAreaFollowsWeightAt(t *testing.T) {
	cells := []WaterCell{
		{GX: 0, GZ: 0, Depth: 2}, {GX: 1, GZ: 1, Depth: 4}, {GX: 2, GZ: 2, Depth: 10},
		{GX: 3, GZ: 3, Depth: 0}, {GX: 4, GZ: 4, Depth: -1},
	}
	band := &FishPaint{Mode: "area", DepthBands: [][2]float64{{0, 5}}}
	if got := FishActivityArea(band, cells); math.Abs(got-2*CellArea) > 1e-9 {
		t.Fatalf("带内 2 格应算 2 格面积，实得 %v", got)
	}
	// A5 陷阱：空带必须先判 len==0，否则 InDepthBand 空带返回 true 会把全图算进分母。
	empty := &FishPaint{Mode: "area"}
	if got := FishActivityArea(empty, cells); got != 0 {
		t.Fatalf("空带活动区应为 0，实得 %v", got)
	}
	global := &FishPaint{Mode: "global"}
	if got := FishActivityArea(global, cells); math.Abs(got-3*CellArea) > 1e-9 {
		t.Fatalf("global 应 3 格，实得 %v", got)
	}
}

// TestDormancyBudgetAreaNoWater 无水域格时区域鱼活动区为 0，预算整段跳过。
func TestDormancyBudgetAreaNoWater(t *testing.T) {
	p := &FishPaint{Mode: "area", ZoneEnabled: true, DepthBands: [][2]float64{{0, 5}},
		FixedPoints: []FixedPoint{{X: 1, Z: 1, Radius: 5, Shape: "round", Active: true}}}
	if got := normalizeHotspotDormancy(p, nil, 1); len(got) != 0 {
		t.Fatalf("无水域格时不应休眠，实得 %d", len(got))
	}
}

// TestWeightAtDepthBands 深度带口径：带内权重、带外 0、水深未知放行、全域鱼在场。
func TestWeightAtDepthBands(t *testing.T) {
	p := FishPaint{Enabled: true, Mode: "area", Weight: 40, DepthBands: [][2]float64{{0, 5}}}
	if got := WeightAt(p, true, 3); got != 40 {
		t.Fatalf("带内应返回权重 40，实得 %v", got)
	}
	if got := WeightAt(p, true, 6); got != 0 {
		t.Fatalf("带外应返回 0，实得 %v", got)
	}
	if got := WeightAt(p, false, 0); got != 40 {
		t.Fatalf("水深未知放行，实得 %v", got)
	}
	p.DepthBands = nil
	if got := WeightAt(p, false, 0); got != 0 {
		t.Fatalf("空带应返回 0，实得 %v", got)
	}
	global := FishPaint{Enabled: true, Mode: "global", Weight: 12}
	if got := WeightAt(global, true, 99); got != 12 {
		t.Fatalf("全域鱼应返回权重，实得 %v", got)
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

func TestActiveHotspotAreaCacheSeparatesDistinctRadii(t *testing.T) {
	// 这些半径持久化到一位小数后都相同，实际参与面积计算的值却不同。
	for _, radius := range []float64{10.01, 10.04, math.Nextafter(10.04, math.Inf(1)), 10.01} {
		points := []FixedPoint{{X: 1234.5, Z: -876.5, Radius: radius, Shape: "round"}}
		if got, want := ActiveHotspotArea(points), math.Pi*radius*radius; got != want {
			t.Fatalf("半径 %v 的面积 = %v，期望 %v", radius, got, want)
		}
	}
}

func TestActiveHotspotAreaCacheSeparatesCoordinatesAndShapes(t *testing.T) {
	anchor := FixedPoint{Radius: 2, Shape: "round"}
	for _, tc := range []struct {
		x, want float64
	}{{2.41, 18}, {2.44, 18.5}, {2.41, 18}} {
		points := []FixedPoint{anchor, {X: tc.x, Radius: 1.5, Shape: "round"}}
		if got := ActiveHotspotArea(points); got != tc.want {
			t.Fatalf("坐标 %v 的并集面积 = %v，期望 %v", tc.x, got, tc.want)
		}
	}
	point := FixedPoint{X: 1111.5, Z: 2222.5, Radius: 3, Shape: "round"}
	if got := ActiveHotspotArea([]FixedPoint{point}); math.Abs(got-math.Pi*9) > 1e-9 {
		t.Fatalf("圆形面积 = %v，期望 %v", got, math.Pi*9)
	}
	point.Shape = "lure"
	if got := ActiveHotspotArea([]FixedPoint{point}); got != 36 {
		t.Fatalf("方形面积 = %v，期望 36", got)
	}
}

func TestHotspotAreaCacheKeySeparatesOneULP(t *testing.T) {
	base := FixedPoint{X: 1.25, Z: -2.5, Radius: 3.75, Shape: "round"}
	baseKey := hotspotAreaCacheKey([]FixedPoint{base})
	if baseKey == "" || hotspotAreaCacheKey([]FixedPoint{base}) != baseKey {
		t.Fatalf("相同 float64 几何的缓存键必须非空且稳定: %q", baseKey)
	}
	cases := []struct {
		name string
		next func(*FixedPoint)
	}{
		{"X", func(fp *FixedPoint) { fp.X = math.Nextafter(fp.X, math.Inf(1)) }},
		{"Z", func(fp *FixedPoint) { fp.Z = math.Nextafter(fp.Z, math.Inf(1)) }},
		{"Radius", func(fp *FixedPoint) { fp.Radius = math.Nextafter(fp.Radius, math.Inf(1)) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			tc.next(&changed)
			if got := hotspotAreaCacheKey([]FixedPoint{changed}); got == baseKey {
				t.Fatalf("%s 相差 1 ULP 的几何不应共用缓存键: %q", tc.name, got)
			}
		})
	}
}

func TestFishPaintSaveAreaCacheOrder(t *testing.T) {
	// 十格水域、权重 10 时，半径 10.04 和 10 的倍率上限分别为 1.91 和 1.93。
	// 被拒的请求也会计算面积，不能影响随后合法的保存，反过来也一样。
	d := floorDeps(0, 1.93)
	p := d.paintRows[0]
	d.paintRows = nil
	p.FixedPoints = p.FixedPoints[:1]
	save := FishPaintSaveHandler(NewService(d))
	for _, tc := range []struct {
		radius float64
		status int
	}{
		{10.04, http.StatusBadRequest},
		{10, http.StatusOK},
		{10.04, http.StatusBadRequest},
	} {
		p.FixedPoints[0].Radius = tc.radius
		data, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		save(w, httptest.NewRequest(http.MethodPost, "/api/fish/paint", bytes.NewReader(data)))
		if w.Code != tc.status {
			t.Fatalf("半径 %v 保存返回 %d，期望 %d，响应 %s", tc.radius, w.Code, tc.status, w.Body)
		}
	}
	if d.saveCalls != 1 {
		t.Fatalf("应仅保存一次，实得 %d 次", d.saveCalls)
	}
}

func TestSavePaintNormalizedGeometryResave(t *testing.T) {
	ctx := t.Context()
	water := make([]WaterCell, 0, 10)
	for i := 0; i < 10; i++ {
		water = append(water, WaterCell{GX: i, GZ: 0, Kind: "river", Depth: 10})
	}
	old := FishPaint{Loc: "loc", FishKey: "fish", Mode: "area", Weight: 10,
		Enabled: true, ZoneEnabled: true, DepthBands: [][2]float64{{0, 20}},
		FixedPoints: []FixedPoint{{X: 4, Z: 4, Radius: 1, Shape: "round", Active: true, Source: "manual"}}}
	req := FishPaint{Loc: "loc", FishKey: "fish", Mode: "area", Weight: 10,
		Enabled: true, ZoneEnabled: true, DepthBands: [][2]float64{{0, 20}},
		FixedPoints: []FixedPoint{{X: 4.04, Z: 4.04, Radius: 1, Shape: "round", Active: true, Source: "manual"}}}
	capBoost := NewService(&testDeps{paintRows: []FishPaint{old}, water: water}).
		hotspotFloorMaxBoost(ctx, "loc", &old)
	if capBoost <= 0 {
		t.Fatalf("封顶倍率应大于 0，实得 %v", capBoost)
	}
	// 既有倍率已略超封顶；只有把同一份原始请求误判成几何变化才会被拦。
	d := &testDeps{paintRows: []FishPaint{old}, water: water, curBoost: capBoost + 0.01}
	if _, _, err := NewService(d).SavePaint(ctx, &req, "test"); err != nil {
		t.Fatalf("重发会归一为同一持久化几何的请求不应被当成几何变化: %v", err)
	}
	if d.saveCalls != 1 {
		t.Fatalf("保存应落库一次，实得 %d", d.saveCalls)
	}

	// 对照：实际改变到不同持久化几何仍必须走封顶校验并拒绝。
	changed := req
	changed.FixedPoints = []FixedPoint{{X: 4.1, Z: 4.04, Radius: 1, Shape: "round", Active: true, Source: "manual"}}
	d2 := &testDeps{paintRows: []FishPaint{old}, water: water, curBoost: capBoost + 0.01}
	if _, _, err := NewService(d2).SavePaint(ctx, &changed, "test"); err == nil {
		t.Fatal("实际几何变化应被冷格下限校验拒绝")
	}
	if d2.saveCalls != 0 {
		t.Fatalf("被拒的几何变化不应落库，实得 %d 次", d2.saveCalls)
	}
}

func TestAreaUnionMatchesFullGrid(t *testing.T) {
	// 两侧热点之间有空列，中间圆与方块相交，边界恰好落在采样中心。
	points := []FixedPoint{
		{X: -25.5, Z: 1.5, Radius: 2},
		{X: 0.25, Z: -0.25, Radius: 3, Shape: "lure"},
		{X: 2.75, Z: 0.75, Radius: 3.5, Shape: "round"},
		{X: 40, Z: -9, Radius: 1.5, Shape: "lure"},
		{X: 15, Z: 0, Radius: 6, Dormant: true},
	}
	// 原始逐格扫描，活动热点包围盒为 [-27.5, 41.5] × [-10.5, 4.25]。
	var want float64
	for x := -27.5 + 0.25; x < 41.5; x += 0.5 {
		for z := -10.5 + 0.25; z < 4.25; z += 0.5 {
			for _, fp := range points {
				if !fp.Dormant && HotspotHit(fp, x, z) {
					want += 0.25
					break
				}
			}
		}
	}
	if got := ActiveHotspotArea(points); got != want {
		t.Fatalf("混合热点并集面积 = %v，整图逐格采样 = %v", got, want)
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
