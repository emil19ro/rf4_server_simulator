package paint

import (
	"math"
	"testing"
)

// 本文件锁定活动区来源的判定口径：
// 涂格优先 → 涂格空回落深度带 → 双空不出。兼容分支 PR-4 才允许删除。

func TestWeightAtCompatibility(t *testing.T) {
	area := FishPaint{Enabled: true, Mode: "area", Weight: 40}
	px, pz := 3*CellM+1, 4*CellM+1

	// 1) 老库：涂格有数据 → 只看涂格，水深/深度带都不参与。
	old := area
	old.Cells = [][3]int{{3, 4, 17}}
	old.DepthBands = [][2]float64{{0, 2}} // 与涂格口径冲突，必须被忽略
	if got := WeightAt(old, px, pz, true, true, 30); got != 17 {
		t.Fatalf("涂格优先: got %v, want 17（老库行为零变化）", got)
	}

	// 2) 混合态：涂格 + 深度带都有数据 → 走涂格。
	mixed := area
	mixed.Cells = [][3]int{{3, 4, 17}}
	mixed.DepthBands = [][2]float64{{2, 8}}
	if got := WeightAt(mixed, px, pz, true, true, 30); got != 17 {
		t.Fatalf("混合态应走涂格: got %v, want 17", got)
	}
	if got := WeightAt(mixed, 5*CellM+1, 4*CellM+1, true, true, 5); got != 0 {
		t.Fatalf("混合态涂格未命中应不出: got %v, want 0", got)
	}

	// 3) 新库：涂格空 + 深度带有数据 → 按带内/带外判定。
	fresh := area
	fresh.DepthBands = [][2]float64{{2, 8}}
	if got := WeightAt(fresh, px, pz, true, true, 5); got != 40 {
		t.Fatalf("新库带内: got %v, want 40", got)
	}
	if got := WeightAt(fresh, px, pz, true, true, 15); got != 0 {
		t.Fatalf("新库带外: got %v, want 0", got)
	}

	// 4) 双空 → 不出。
	empty := area
	if got := WeightAt(empty, px, pz, true, true, 5); got != 0 {
		t.Fatalf("双空应不出: got %v, want 0", got)
	}
}

func TestWeightAtCompatibilityFloatBands(t *testing.T) {
	// 库里真实例子：bream [0.05,5.0]、c_barbel [0.3,4.0] 都是浮点/浅水带。
	p := FishPaint{Enabled: true, Mode: "area", Weight: 40,
		DepthBands: [][2]float64{{0.05, 5.0}}}
	if got := WeightAt(p, 0, 0, true, true, 0.18); got != 40 {
		t.Fatalf("浅水带 0.18 应命中: got %v, want 40", got)
	}
	if got := WeightAt(p, 0, 0, true, true, 5.01); got != 0 {
		t.Fatalf("带上沿外 5.01 应不出: got %v, want 0", got)
	}
	// 水深未知时放行，避免水深遮罩缺失整图干空。
	if got := WeightAt(p, 0, 0, true, false, 0); got != 40 {
		t.Fatalf("水深未知应放行: got %v, want 40", got)
	}
}

func TestWeightAtCompatibilityGlobalUnaffected(t *testing.T) {
	// global 鱼不看水层：深度带有无都不影响出鱼。
	p := FishPaint{Enabled: true, Mode: "global", Weight: 40,
		DepthBands: [][2]float64{{1, 4.8}}}
	for _, dm := range []float64{0, 3, 100} {
		if got := WeightAt(p, 0, 0, true, true, dm); got != 40 {
			t.Fatalf("global depth=%v: got %v, want 40", dm, got)
		}
	}
	// 无效坐标对 global 也无影响。
	if got := WeightAt(p, math.NaN(), math.NaN(), true, true, 3); got != 40 {
		t.Fatalf("global NaN coords: got %v, want 40", got)
	}
}

func TestWeightAtCompatibilityLegacyCases(t *testing.T) {
	// 老库既有行为逐条保持：deep 阈值、disabled、未配置。
	p := FishPaint{Enabled: true, Mode: "deep", Weight: 40, DeepMinM: 8}
	if got := WeightAt(p, 0, 0, true, true, 4); got != 0 {
		t.Fatalf("deep 浅: %v", got)
	}
	if got := WeightAt(p, 0, 0, true, true, 12); got != 40 {
		t.Fatalf("deep 深: %v", got)
	}
	p.Enabled = false
	if got := WeightAt(p, 0, 0, true, true, 12); got != -1 {
		t.Fatalf("disabled: %v", got)
	}
}

func TestValidateDepthBandOnlyHotspotAllowed(t *testing.T) {
	// 只有深度带、没有 Cells 的区域鱼仍可带手涂热点：ValidateHotspot
	// 不能拿空的 Cells 当活动区，否则后台任何一次保存都会被拒。
	p := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 40,
		Color: "#fff", Enabled: true,
		DepthBands: [][2]float64{{0.05, 5}},
		ZoneCells:  [][2]int{{1, 2}},
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("仅深度带 + 热点应可保存: %v", err)
	}
	if err := p.ValidateFixedPoints(); err != nil {
		t.Fatalf("固定点校验不应误报: %v", err)
	}
}
