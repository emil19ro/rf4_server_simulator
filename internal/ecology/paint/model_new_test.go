package paint

import (
	"encoding/json"
	"math"
	"testing"
)

// 本文件只测本 PR 新增的模型方法；旧 WeightAt/Cells 口径由既有 paint_test.go 覆盖。

func TestNewModelFixedPointZeroCoordKept(t *testing.T) {
	// 显式写 0 是合法世界坐标，不能被当成「缺坐标」回推格中心。
	var fp FixedPoint
	if err := json.Unmarshal([]byte(`{"gx":0,"gz":25,"x":0,"z":200,"radius":4}`), &fp); err != nil {
		t.Fatal(err)
	}
	if !fp.XPresent || !fp.ZPresent {
		t.Fatalf("XPresent/ZPresent = %t/%t, want true/true", fp.XPresent, fp.ZPresent)
	}
	p := &FishPaint{FixedPoints: []FixedPoint{fp}}
	p.NormalizeFixedPoints()
	if len(p.FixedPoints) != 1 || p.FixedPoints[0].X != 0 || p.FixedPoints[0].Z != 200 {
		t.Fatalf("合法 0 坐标被搬走: %+v", p.FixedPoints)
	}
}

func TestNewModelNormalizeAndDedupAreSeparate(t *testing.T) {
	// 读取侧只归一、不删点：两个完全相同的点经 Normalize 后仍是 2 个。
	p := &FishPaint{FixedPoints: []FixedPoint{
		{X: 10, Z: 10, Radius: 5, Shape: "round", Active: true},
		{X: 10, Z: 10, Radius: 5, Shape: "round", Active: true},
		{X: 30, Z: 30, Radius: 5, Shape: "round", Active: true},
	}}
	p.NormalizeFixedPoints()
	if len(p.FixedPoints) != 3 {
		t.Fatalf("NormalizeFixedPoints 删了点: len=%d", len(p.FixedPoints))
	}
	p.DedupFixedPoints()
	if len(p.FixedPoints) != 2 {
		t.Fatalf("DedupFixedPoints 未收敛重复点: len=%d", len(p.FixedPoints))
	}
}

func TestNewModelDedupPreserveQuota(t *testing.T) {
	// preserve 名额保留库里已有的重复点，只收敛新上送的重复点。
	p := &FishPaint{FixedPoints: []FixedPoint{
		{X: 10, Z: 10, Radius: 5, Shape: "round"},
		{X: 10, Z: 10, Radius: 5, Shape: "round"},
		{X: 10, Z: 10, Radius: 5, Shape: "round"},
	}}
	quota := map[string]int{FixedPointGeomKey(p.FixedPoints[0]): 2}
	p.DedupFixedPoints(quota)
	if len(p.FixedPoints) != 2 {
		t.Fatalf("preserve 名额未生效: len=%d", len(p.FixedPoints))
	}
}

func TestNewModelDepthBandsNormalizeAndHit(t *testing.T) {
	p := &FishPaint{DepthBands: [][2]float64{
		{8, 2},   // 反向 → 归一为 [2,8]
		{2.5, 6}, // 与上一段重叠 → 合并
		{19, 19}, // hi-lo<0.01 → 丢弃
	}}
	p.NormalizeDepthBands()
	if len(p.DepthBands) != 1 || p.DepthBands[0][0] != 2 || p.DepthBands[0][1] != 8 {
		t.Fatalf("深度带归一/合并错误: %+v", p.DepthBands)
	}
	if !p.InDepthBand(5) || p.InDepthBand(15) {
		t.Fatalf("InDepthBand 判定错误: bands=%+v", p.DepthBands)
	}
	// 无带 = 不限制。
	empty := FishPaint{}
	if !empty.InDepthBand(999) {
		t.Fatal("无深度带时应不限制")
	}
}

func TestNewModelEffectiveHotspots(t *testing.T) {
	p := &FishPaint{
		FixedPoints:  []FixedPoint{{X: 10, Z: 10, Radius: 5, Shape: "round"}},
		SharedPoints: []FixedPoint{{X: 10, Z: 10, Radius: 5, Shape: "round"}, {X: 30, Z: 30, Radius: 4, Shape: "round"}},
	}
	got := p.EffectiveHotspots()
	if len(got) != 2 {
		t.Fatalf("EffectiveHotspots 去重/合并错误: len=%d %+v", len(got), got)
	}
}

func TestNewModelWeightAtBands(t *testing.T) {
	base := FishPaint{Enabled: true, Mode: "global", Weight: 40}
	if got := WeightAtBands(base, false, 0); got != 40 {
		t.Fatalf("global: %v", got)
	}
	base.Mode = "area"
	if got := WeightAtBands(base, true, 5); got != 0 {
		t.Fatalf("area 无带应不出: %v", got)
	}
	base.DepthBands = [][2]float64{{2, 8}}
	if got := WeightAtBands(base, true, 5); got != 40 {
		t.Fatalf("area 带内: %v", got)
	}
	if got := WeightAtBands(base, true, 15); got != 0 {
		t.Fatalf("area 带外: %v", got)
	}
	if got := WeightAtBands(base, false, 15); got != 40 {
		t.Fatalf("area 水深未知应放行: %v", got)
	}
	base.Enabled = false
	if got := WeightAtBands(base, true, 5); got != -1 {
		t.Fatalf("disabled: %v", got)
	}
	// 旧 WeightAt 仍走 Cells 口径，未被本 PR 改动：确认行为保持。
	legacy := FishPaint{Enabled: true, Mode: "area", Weight: 40, Cells: [][3]int{{3, 4, 17}}}
	if got := WeightAt(legacy, 3*CellM+1, 4*CellM+1, true, false, 0); got != 17 {
		t.Fatalf("旧 WeightAt 行为被改动: %v", got)
	}
}

func TestNewModelWorldCoordinateGuard(t *testing.T) {
	// 格上限 8192 不能当米数用：合法世界坐标 24000 米（第 3000 格）不能被搬走。
	p := &FishPaint{FixedPoints: []FixedPoint{{GX: 3000, GZ: 3000, X: 24000, Z: 24000, Radius: 4}}}
	p.NormalizeFixedPoints()
	got := p.FixedPoints[0]
	if got.X != 24000 || got.Z != 24000 || got.GX != 3000 || got.GZ != 3000 {
		t.Fatalf("合法世界坐标被搬走: %+v", got)
	}
	if err := p.ValidateFixedPoints(); err != nil {
		t.Fatalf("合法坐标校验失败: %v", err)
	}

	// 未经归一的脏数据必须在校验阶段被发现，而不是只查派生格号。
	bad := FishPaint{FixedPoints: []FixedPoint{{X: 1e9, Z: 0}}}
	if err := bad.ValidateFixedPoints(); err == nil {
		t.Fatal("X=1e9 应被 ValidateFixedPoints 拒绝")
	}

	// 同科临时热点沿用同一米数上限。
	s := &FishPaint{SharedPoints: []FixedPoint{{X: 24000, Z: 24000, Radius: 4}}}
	s.NormalizeSharedPoints()
	if len(s.SharedPoints) != 1 || s.SharedPoints[0].X != 24000 || s.SharedPoints[0].GX != 3000 {
		t.Fatalf("SharedPoints 世界坐标被搬走: %+v", s.SharedPoints)
	}
}

func TestNewModelValidateNormalizesLegacyDirtyPoints(t *testing.T) {
	// P2-2：现网库 500 行热点里有少数点缺 x/z。这类脏点经 Validate() 内的归一
	// 回推成合法坐标后应通过校验，不能因为挂了 ValidateFixedPoints 就把老数据
	// 的「读→存」打挂（否则相当于一保存就丢整条鱼的配置）。
	var fp []FixedPoint
	if err := json.Unmarshal([]byte(`[{"gx":3,"gz":4,"active":true,"radius":5}]`), &fp); err != nil {
		t.Fatal(err)
	}
	if fp[0].XPresent || fp[0].ZPresent {
		t.Fatalf("缺坐标应记录为 false: %+v", fp[0])
	}
	p := FishPaint{Loc: "lake", FishKey: "salvel_l", Mode: "area", Weight: 40,
		Enabled: true, Cells: [][3]int{{1, 2, 40}}, FixedPoints: fp}
	if err := p.Validate(); err != nil {
		t.Fatalf("历史缺点归一后应通过 Validate: %v", err)
	}
	if got := p.FixedPoints[0]; math.Abs(got.X-28) > 1e-6 || math.Abs(got.Z-36) > 1e-6 {
		t.Fatalf("缺点应按格中心回推: %+v", got)
	}
	if err := p.ValidateFixedPoints(); err != nil {
		t.Fatalf("归一后固定点应过校验: %v", err)
	}
}

func TestNewModelPrefDepthNormalize(t *testing.T) {
	p := &FishPaint{PrefDepth: 100.126}
	p.NormalizePrefDepth()
	if p.PrefDepth != 100.13 {
		t.Fatalf("最爱水深应按厘米取整: %v", p.PrefDepth)
	}
	p.PrefDepth = -5
	p.NormalizePrefDepth()
	if p.PrefDepth != 0 {
		t.Fatalf("负水深应收敛到 0: %v", p.PrefDepth)
	}
	p.PrefDepth = 999
	p.NormalizePrefDepth()
	if p.PrefDepth != 500 {
		t.Fatalf("超上限应收敛到 500: %v", p.PrefDepth)
	}
}

func TestNewModelInDepthBandReversed(t *testing.T) {
	p := FishPaint{DepthBands: [][2]float64{{8, 2}}}
	if !p.InDepthBand(5) || p.InDepthBand(9) {
		t.Fatalf("反向区间应交换两端后判定: bands=%+v", p.DepthBands)
	}
}

func TestNewModelWeightAtBandsDeep(t *testing.T) {
	p := FishPaint{Enabled: true, Mode: "deep", Weight: 40, DeepMinM: 10}
	if got := WeightAtBands(p, true, 20); got != 40 {
		t.Fatalf("deep 深水应出鱼: %v", got)
	}
	if got := WeightAtBands(p, true, 5); got != 0 {
		t.Fatalf("deep 浅水应不出: %v", got)
	}
	if got := WeightAtBands(p, false, 20); got != 0 {
		t.Fatalf("deep 水深未知应与 WeightAt 一致返回 0: %v", got)
	}
}
