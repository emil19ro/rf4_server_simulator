package paint

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"math/rand"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWeightAt(t *testing.T) {
	base := FishPaint{Enabled: true, Mode: "global", Weight: 40, DeepMinM: 8}
	if got := WeightAt(base, 0, 0, true, false, 0); got != 40 {
		t.Fatalf("global: %v", got)
	}
	base.Mode = "deep"
	if got := WeightAt(base, 0, 0, true, true, 4); got != 0 {
		t.Fatalf("deep shallow: %v", got)
	}
	if got := WeightAt(base, 0, 0, true, true, 12); got != 40 {
		t.Fatalf("deep enough: %v", got)
	}
	base.Mode = "area"
	base.Cells = [][3]int{{3, 4, 17}}
	if got := WeightAt(base, 3*CellM+1, 4*CellM+1, true, false, 0); got != 17 {
		t.Fatalf("area hit: %v", got)
	}
	if got := WeightAt(base, 5*CellM+1, 4*CellM+1, true, false, 0); got != 0 {
		t.Fatalf("area miss: %v", got)
	}
	base.Enabled = false
	if got := WeightAt(base, 0, 0, true, false, 0); got != -1 {
		t.Fatalf("disabled: %v", got)
	}
}

func TestNormalizeAndValidate(t *testing.T) {
	p := FishPaint{Loc: " lake ", FishKey: "bream", Mode: "area", Weight: 20, ZoneMode: "bogus",
		Cells:  [][3]int{{1, 1, 3}, {1, 1, 7}, {2, 2, 5}},
		Points: [][2]int{{1, 1}, {1, 1}, {2, 2}}}
	p.NormalizeCells()
	p.NormalizePoints()
	if len(p.Cells) != 2 || p.Cells[0][2] != 7 {
		t.Fatalf("cells: %+v", p.Cells)
	}
	if len(p.Points) != 2 {
		t.Fatalf("points: %+v", p.Points)
	}
	p.ZoneMode = "" // 空值由 Validate 归一为 random
	if err := p.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if p.ZoneMode != ZoneModeRandom || p.Loc != "lake" || p.DeepMinM != 8 {
		t.Fatalf("normalize: %+v", p)
	}
	// 生态化后热点区只按手涂格生效，zone_mode 是旧兼容字段，点位退化为
	// 每条鱼自身的视觉证据标记；fixed 模式不再校验点位数量。
	p.ZoneMode = ZoneModeFixed
	p.Points = [][2]int{{1, 1}}
	if err := p.Validate(); err != nil {
		t.Fatalf("fixed mode with 1 point should pass after ecology change: %v", err)
	}
}

func TestValidateHotspotAreaFish(t *testing.T) {
	// 区域鱼热点必须落在活动区内，且不得覆盖整块活动区。
	base := FishPaint{Loc: "lake", FishKey: "bream", Mode: "area", Weight: 20, DeepMinM: 8,
		Cells: [][3]int{{1, 1, 3}, {2, 2, 5}, {3, 3, 7}}}
	ok := base
	ok.ZoneCells = [][2]int{{1, 1}, {2, 2}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid hotspot rejected: %v", err)
	}
	outside := base
	outside.ZoneCells = [][2]int{{9, 9}}
	if err := outside.Validate(); err == nil {
		t.Fatal("hotspot outside activity cells must fail")
	}
	full := base
	full.ZoneCells = [][2]int{{1, 1}, {2, 2}, {3, 3}}
	if err := full.Validate(); err == nil {
		t.Fatal("hotspot covering whole activity area must fail")
	}
}

func TestGenerateZoneModes(t *testing.T) {
	painted := make([][2]int, 0, 60)
	for gx := 0; gx < 10; gx++ {
		for gz := 0; gz < 6; gz++ {
			painted = append(painted, [2]int{gx, gz})
		}
	}
	points := [][2]int{{1, 1}, {2, 2}, {3, 3}, {4, 4}, {5, 5}, {6, 6}}
	epoch := Epoch(time.Now())
	fixed := GenerateZone("lake", "bream", "area", painted, epoch, 128, 4, 0, nil,
		ZoneOpts{Side: 3, ZoneMode: ZoneModeFixed, Points: points})
	if len(fixed.Centers) == 0 {
		t.Fatal("fixed zone has no centers")
	}
	for _, c := range fixed.Centers {
		hit := false
		for _, p := range points {
			if c == p {
				hit = true
			}
		}
		if !hit {
			t.Fatalf("fixed center not from points: %v", c)
		}
	}
	mixed := GenerateZone("lake", "bream", "area", painted, epoch, 128, 4, 0, nil,
		ZoneOpts{Side: 3, ZoneMode: ZoneModeMixed, Points: points})
	fixedHit := false
	for _, c := range mixed.Centers {
		for _, p := range points {
			if c == p {
				fixedHit = true
			}
		}
	}
	if !fixedHit {
		t.Fatal("mixed zone has no fixed point")
	}
	again := GenerateZone("lake", "bream", "area", painted, epoch, 128, 4, 0, nil,
		ZoneOpts{Side: 3, ZoneMode: ZoneModeFixed, Points: points})
	if len(again.Cells) != len(fixed.Cells) {
		t.Fatal("generation is not deterministic for same seed")
	}
	s7, e7 := Profile(7)
	s12, e12 := Profile(12)
	if s7 != 4 || e7 != 1 || s12 != 5 || e12 != 2 {
		t.Fatal("group profile drifted")
	}
	if BlockCount("area", rand.New(rand.NewSource(1))) < 1 {
		t.Fatal("block count must be positive")
	}
}

func TestBuildZonesGroupAndManual(t *testing.T) {
	in := BuildInput{
		Loc: "lake", Epoch: 100, Span: 128, Boost: 4,
		Roster: []RosterEntry{{FishKey: "bream", Catches: 40}, {FishKey: "bream2", Catches: 30}, {FishKey: "perch", Catches: 20}},
		Paints: map[string]FishPaint{
			"bream":  {Mode: "area", Group: "breams", ZoneEnabled: true, ZoneMode: ZoneModeFixed, Points: [][2]int{{3, 3}, {4, 4}, {5, 5}, {6, 6}, {7, 7}}, Cells: [][3]int{{3, 3, 2}, {4, 4, 2}, {5, 5, 2}}},
			"bream2": {Mode: "area", Group: "breams", ZoneEnabled: true, ZoneMode: ZoneModeFixed, Cells: [][3]int{{6, 6, 2}}},
		},
		Water: []WaterCell{{GX: 3, GZ: 3, Kind: "river", Depth: 20}, {GX: 4, GZ: 4, Kind: "river", Depth: 20},
			{GX: 5, GZ: 5, Kind: "river", Depth: 20}, {GX: 6, GZ: 6, Kind: "river", Depth: 20}, {GX: 7, GZ: 7, Kind: "river", Depth: 20}},
		Manual: map[string]FishActiveZone{"bream2": {Cells: [][2]int{{20, 20}}, Centers: [][2]int{{20, 20}}, TempWeight: 9, Side: 3}},
	}
	zones := BuildZones(in)
	if len(zones) != 3 {
		t.Fatalf("zones: %d", len(zones))
	}
	a, b := zones[0], zones[1]
	if len(a.Cells) != 1 || len(b.Cells) != 1 || a.Cells[0] != b.Cells[0] {
		t.Fatalf("same group must share cells: %+v %+v", a, b)
	}
	if !b.Manual || b.TempWeight != 9 || b.Cells[0] != [2]int{20, 20} {
		t.Fatalf("manual override lost: %+v", b)
	}
	if len(zones[2].Cells) != 0 || zones[2].Mode != "global" {
		t.Fatalf("global fish should have empty zone: %+v", zones[2])
	}
}

func TestBuildZonesGlobalUniversalPointsAndExclusive(t *testing.T) {
	globalPoints := [][2]int{{1, 1}, {12, 1}, {24, 1}, {36, 1}, {48, 1}}
	areaPoints := [][2]int{{1, 60}, {12, 60}, {24, 60}, {36, 60}, {48, 60}}
	makeWater := func(points [][2]int) []WaterCell {
		var out []WaterCell
		seen := map[[2]int]bool{}
		for _, p := range points {
			for dx := -1; dx <= 1; dx++ {
				for dz := -1; dz <= 1; dz++ {
					k := [2]int{p[0] + dx, p[1] + dz}
					if seen[k] {
						continue
					}
					seen[k] = true
					out = append(out, WaterCell{GX: k[0], GZ: k[1], Kind: "river", Depth: 20})
				}
			}
		}
		return out
	}
	water := append(makeWater(globalPoints), makeWater(areaPoints)...)
	var areaCells [][3]int
	for _, p := range areaPoints {
		areaCells = append(areaCells, [3]int{p[0], p[1], 30})
	}
	in := BuildInput{
		Loc: "lake", Epoch: 100, Span: 128, Boost: 4,
		Roster: []RosterEntry{{FishKey: "g1", Catches: 50}, {FishKey: "g2", Catches: 40}, {FishKey: "a1", Catches: 30}},
		Paints: map[string]FishPaint{
			"g1": {Mode: "global", ZoneEnabled: true},
			"g2": {Mode: "global", ZoneEnabled: false},
			"a1": {Mode: "area", ZoneEnabled: true, ZoneMode: ZoneModeFixed, Points: areaPoints, Cells: areaCells},
		},
		GlobalZone: GlobalZonePoints{ZoneMode: ZoneModeFixed, Points: globalPoints},
		Water:      water,
	}
	zones := BuildZones(in)
	if len(zones) != 3 {
		t.Fatalf("zones=%d want 3", len(zones))
	}
	byKey := map[string]FishActiveZone{}
	for _, z := range zones {
		byKey[z.FishKey] = z
	}
	if len(byKey["g1"].Cells) == 0 {
		t.Fatalf("enabled global fish got no zone: %+v", byKey["g1"])
	}
	if len(byKey["g2"].Cells) != 0 {
		t.Fatalf("disabled global fish still has zone: %+v", byKey["g2"])
	}
	if len(byKey["a1"].Cells) == 0 {
		t.Fatalf("area fish lost its own points: %+v", byKey["a1"])
	}
	occupied := map[[2]int]string{}
	for _, key := range []string{"g1", "a1"} {
		for _, c := range byKey[key].Cells {
			p := [2]int{c[0], c[1]}
			if prev, ok := occupied[p]; ok {
				t.Fatalf("cell %v occupied by both %s and %s", p, prev, key)
			}
			occupied[p] = key
		}
	}
	for _, c := range byKey["g1"].Cells {
		hit := false
		for _, p := range globalPoints {
			if c[0] >= p[0]-1 && c[0] <= p[0]+1 && c[1] >= p[1]-1 && c[1] <= p[1]+1 {
				hit = true
			}
		}
		if !hit {
			t.Fatalf("global zone left universal points: %v", c)
		}
	}
}

func TestWebFS(t *testing.T) {
	f, err := fs.ReadFile(WebFS(), "paint.js")
	if err != nil {
		t.Fatalf("embed paint.js: %v", err)
	}
	if len(f) < 1000 {
		t.Fatal("embedded paint.js looks empty")
	}
}

// zoneConfigDeps 只记录 SaveZoneConfig 会用到的调用，其余接口给空实现。
type zoneConfigDeps struct {
	configs           []ZoneConfigItem
	queues            []string
	audits            []string
	water             []WaterCell
	replacedRows      []FishPaint
	replacedBoosts    map[string]FishBoost
	saveCalls         int
	clearCalls        int
	replaceCalls      int
	waterCalls        int
	paintCalls        int
	paintRows         []FishPaint
	pushErr           error
	zoneConfigErr     error
	waterErr          error
	curBoost          float64 // FishBoostFor 返回的当前倍率；0 时默认 3.75
	previewBoost      float64 // PreviewFishBoost 返回的目标倍率；由测试设置
	setBaseCalls      int
	setRarityCalls    int
	updateBoostCalls  int
	fixedPointWrites  [][]FixedPoint // SetFishPaintFixedPoints 每次写入的点副本
	sharedPointWrites [][]FixedPoint // SetFishPaintSharedPoints 每次写入的点副本
	savedFixedPoints  [][]FixedPoint // SaveFishPaint 每次保存的点副本（SetFixedPoints 走整行 upsert）
	zoneEnabledWrites int            // SetFishPaintZoneEnabled 调用次数（P3-4 断言被拒时不写）
	fixedPointErr     error          // SetFishPaintFixedPoints 注入失败：休眠落库失败时开关必须不写
	mapHalfWidthM     float64        // MapHalfWidthM 返回值；>0 视为已知地图
}

func (d *zoneConfigDeps) ListFishPaint(context.Context, string) ([]FishPaint, error) {
	d.paintCalls++
	return append([]FishPaint(nil), d.paintRows...), nil
}
func (d *zoneConfigDeps) FishPaintWeightLimit(context.Context, string) int        { return 100 }
func (d *zoneConfigDeps) FishPaintPresets(context.Context, string) map[string]int { return nil }
func (d *zoneConfigDeps) FishExists(context.Context, string) (bool, error)        { return true, nil }
func (d *zoneConfigDeps) ReplaceFishPaintLoc(_ context.Context, _ string, rows []FishPaint, boosts map[string]FishBoost, _ string) error {
	d.replaceCalls++
	d.replacedRows = append([]FishPaint(nil), rows...)
	d.replacedBoosts = boosts
	return nil
}
func (d *zoneConfigDeps) DeleteFishPaint(context.Context, string, string) error { return nil }
func (d *zoneConfigDeps) ClearFishPaintLoc(context.Context, string) error {
	d.clearCalls++
	return nil
}
func (d *zoneConfigDeps) SetFishPaintFixedPoints(_ context.Context, _, _ string, points []FixedPoint, _ string) error {
	d.fixedPointWrites = append(d.fixedPointWrites, append([]FixedPoint(nil), points...))
	return d.fixedPointErr
}
func (d *zoneConfigDeps) SaveFishPaint(_ context.Context, p *FishPaint, _ string) error {
	d.saveCalls++
	d.savedFixedPoints = append(d.savedFixedPoints, append([]FixedPoint(nil), p.FixedPoints...))
	return nil
}
func (d *zoneConfigDeps) SetFishPaintSharedPoints(_ context.Context, _, _ string, points []FixedPoint, _ string) error {
	d.sharedPointWrites = append(d.sharedPointWrites, append([]FixedPoint(nil), points...))
	return nil
}
func (d *zoneConfigDeps) SetFishPaintGroup(context.Context, string, string, string, string) error {
	return nil
}
func (d *zoneConfigDeps) FishLayer(context.Context, string) (float64, float64, float64, bool) {
	return 0, 0, 0, false
}
func (d *zoneConfigDeps) FishPaintGroupFor(context.Context, string, string) string { return "" }
func (d *zoneConfigDeps) FishPaintGroupKeys(context.Context, string, string, string) ([]string, error) {
	return nil, nil
}
func (d *zoneConfigDeps) SetFishPaintZoneConfigs(_ context.Context, _ string, items []ZoneConfigItem) error {
	d.configs = append(d.configs, items...)
	return nil
}
func (d *zoneConfigDeps) SetFishPaintZoneConfigForKeys(_ context.Context, _ string, keys []string, mode string, points [][2]int) error {
	if d.zoneConfigErr != nil {
		return d.zoneConfigErr
	}
	for _, key := range keys {
		d.configs = append(d.configs, ZoneConfigItem{FishKey: key, ZoneMode: mode, ZonePoints: points})
	}
	return nil
}
func (d *zoneConfigDeps) SetFishPaintZoneEnabled(context.Context, string, string, bool) error {
	d.zoneEnabledWrites++
	return nil
}
func (d *zoneConfigDeps) GetGlobalZonePoints(_ context.Context, loc string) (GlobalZonePoints, error) {
	return GlobalZonePoints{Loc: loc}, nil
}
func (d *zoneConfigDeps) SaveGlobalZonePoints(context.Context, *GlobalZonePoints, string) error {
	return nil
}
func (d *zoneConfigDeps) ClearGlobalZonePoints(context.Context, string) error { return nil }
func (d *zoneConfigDeps) ListFishWaterCells(context.Context, string) ([]WaterCell, error) {
	d.waterCalls++
	if d.waterErr != nil {
		return nil, d.waterErr
	}
	return append([]WaterCell(nil), d.water...), nil
}
func (d *zoneConfigDeps) ReplaceFishWaterCells(context.Context, string, []WaterCell) error {
	return nil
}
func (d *zoneConfigDeps) TrimGlobalHotspotsToWater(context.Context, string, []WaterCell, string) (int, int, error) {
	return 0, 0, nil
}
func (d *zoneConfigDeps) ListFishActiveZones(context.Context) ([]FishActiveZone, error) {
	return nil, nil
}
func (d *zoneConfigDeps) UpdateFishActiveZoneEdit(context.Context, string, string, *float64, *[][2]int, *[][2]int) error {
	return nil
}
func (d *zoneConfigDeps) ClearFishActiveZoneManual(context.Context, string) error { return nil }
func (d *zoneConfigDeps) UpdateFishBoost(context.Context, string, string, float64, string) error {
	d.updateBoostCalls++
	return nil
}
func (d *zoneConfigDeps) FishBoostFor(context.Context, string, string) (float64, string, bool) {
	cur := d.curBoost
	if cur == 0 {
		cur = 3.75
	}
	return cur, "fish_config_all_20261202_tier6_8_15", true
}
func (d *zoneConfigDeps) FishBoostBaseFor(context.Context, string, string) float64 { return 15 }
func (d *zoneConfigDeps) SetFishBoostBase(context.Context, string, string, float64, string) error {
	d.setBaseCalls++
	return nil
}
func (d *zoneConfigDeps) FishRarityOverrideFor(context.Context, string, string) int64 { return 0 }
func (d *zoneConfigDeps) SetFishRarityOverride(context.Context, string, string, int64, string) error {
	d.setRarityCalls++
	return nil
}
func (d *zoneConfigDeps) PreviewFishBoost(_ context.Context, _, _ string, baseOverride float64, rarityOverride int64) float64 {
	if d.previewBoost > 0 {
		return d.previewBoost
	}
	// 未显式设置时，按传入候选做一个可预期的最低限度模拟（仅供不受封顶约束的用例）。
	return 3.75
}
func (d *zoneConfigDeps) Hotspots(context.Context, string) ([]HotSpotRow, error) { return nil, nil }
func (d *zoneConfigDeps) MapHalfWidthM(context.Context, string) (float64, bool) {
	if d.mapHalfWidthM > 0 {
		return d.mapHalfWidthM, true
	}
	return 0, false
}
func (d *zoneConfigDeps) TunableGet(context.Context, string) (string, bool, error) {
	return "", false, nil
}
func (d *zoneConfigDeps) TunableSet(context.Context, string, string, string) error { return nil }
func (d *zoneConfigDeps) QueuePush(_ context.Context, payload string) error {
	if d.pushErr != nil {
		return d.pushErr
	}
	d.queues = append(d.queues, payload)
	return nil
}
func (d *zoneConfigDeps) Audit(_ context.Context, _, action, _, detail string) error {
	d.audits = append(d.audits, action+" "+detail)
	return nil
}
func (d *zoneConfigDeps) Warn(string, ...any)        {}
func (d *zoneConfigDeps) Actor(*http.Request) string { return "test" }

func TestSaveZoneConfigImmediate(t *testing.T) {
	d := &zoneConfigDeps{}
	sv := NewService(d)
	pts := [][2]int{{1, 1}, {2, 2}, {3, 3}, {4, 4}, {5, 5}, {5, 5}}
	err := sv.SaveZoneConfig(context.Background(), "琥珀湖", []ZoneConfigItem{
		{FishKey: "carp", ZoneMode: "fixed", ZonePoints: pts},
		{FishKey: "bream", ZoneMode: "bogus", ZonePoints: nil},
	}, "test")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(d.configs) != 2 || d.configs[0].ZoneMode != ZoneModeFixed || d.configs[1].ZoneMode != ZoneModeRandom {
		t.Fatalf("configs: %+v", d.configs)
	}
	if len(d.configs[0].ZonePoints) != 5 {
		t.Fatalf("duplicate points not removed: %+v", d.configs[0].ZonePoints)
	}
	if len(d.queues) != 1 || !strings.Contains(d.queues[0], "invalidate_fish_paint") || !strings.Contains(d.queues[0], "琥珀湖") {
		t.Fatalf("queue: %+v", d.queues)
	}
	if len(d.audits) != 1 || !strings.Contains(d.audits[0], "fish_zone_config_save") {
		t.Fatalf("audit: %+v", d.audits)
	}

	d2 := &zoneConfigDeps{}
	if err := NewService(d2).SaveZoneConfig(context.Background(), "琥珀湖", []ZoneConfigItem{
		{FishKey: "carp", ZoneMode: "fixed", ZonePoints: [][2]int{{1, 1}}},
	}, "test"); err == nil || len(d2.configs) != 0 {
		t.Fatalf("fixed mode with 1 point must be rejected, configs=%+v err=%v", d2.configs, err)
	}
}

func TestSavePaintRejectsGlobalHotspotOutsideWater(t *testing.T) {
	d := &zoneConfigDeps{water: []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}}}
	sv := NewService(d)
	p := &FishPaint{
		Loc: "琥珀湖", FishKey: "carp", Mode: "global", Weight: 20, Color: "#fff",
		DeepMinM: 8, ZoneEnabled: true, ZoneCells: [][2]int{{9, 9}},
	}
	if _, _, err := sv.SavePaint(context.Background(), p, "test"); err == nil || !strings.Contains(err.Error(), "不在水域") {
		t.Fatalf("SavePaint error=%v, want water validation", err)
	}
	if d.saveCalls != 0 {
		t.Fatalf("invalid hotspot reached SaveFishPaint: calls=%d", d.saveCalls)
	}
}

func TestSavePaintRejectsDeepHotspotBelowThreshold(t *testing.T) {
	d := &zoneConfigDeps{water: []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 10}}}
	sv := NewService(d)
	p := &FishPaint{
		Loc: "琥珀湖", FishKey: "carp", Mode: "deep", Weight: 20, Color: "#fff",
		DeepMinM: 15, ZoneEnabled: true, ZoneCells: [][2]int{{1, 1}},
	}
	if _, _, err := sv.SavePaint(context.Background(), p, "test"); err == nil || !strings.Contains(err.Error(), "阈值范围") {
		t.Fatalf("SavePaint error=%v, want deep threshold validation", err)
	}
}

func TestSavePaintWarningLevels(t *testing.T) {
	base := func() *FishPaint {
		return &FishPaint{Loc: "琥珀湖", FishKey: "carp", Mode: "global", Weight: 20, Color: "#fff", DeepMinM: 8}
	}
	// 缓存推送失败：主记录已落库，记 error 级 warning，不阻断。
	d := &zoneConfigDeps{pushErr: errors.New("queue down")}
	slept, warnings, err := NewService(d).SavePaint(context.Background(), base(), "test")
	if err != nil || slept != nil || d.saveCalls != 1 {
		t.Fatalf("queue failure should not block: err=%v slept=%v calls=%d", err, slept, d.saveCalls)
	}
	if len(warnings) != 1 || warnings[0].Level != "error" || !strings.Contains(warnings[0].Message, "缓存刷新指令未送达") {
		t.Fatalf("cache failure warning: %+v", warnings)
	}
	// 同科派生数据失败：记 warn 级，不阻断。
	d2 := &zoneConfigDeps{zoneConfigErr: errors.New("write blocked")}
	p2 := base()
	p2.Group = "cyprinidae"
	_, warnings, err = NewService(d2).SavePaint(context.Background(), p2, "test")
	if err != nil || len(warnings) != 1 || warnings[0].Level != "warn" || !strings.Contains(warnings[0].Message, "同科固定点位未同步") {
		t.Fatalf("group sync warning: warnings=%+v err=%v", warnings, err)
	}
}

func TestSavePaintReusesWaterCellsOnce(t *testing.T) {
	d := &zoneConfigDeps{water: []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}}}
	p := &FishPaint{Loc: "琥珀湖", FishKey: "carp", Mode: "global", Weight: 20, Color: "#fff", DeepMinM: 8}
	if _, _, err := NewService(d).SavePaint(context.Background(), p, "test"); err != nil {
		t.Fatal(err)
	}
	// 一次保存只查一次全图水纹；同科成员复用调用方传入的 cells。
	if d.waterCalls != 1 {
		t.Fatalf("水纹查询 %d 次，期望 1 次", d.waterCalls)
	}
}

func TestSavePaintPushesInvalidateWithLoc(t *testing.T) {
	d := &zoneConfigDeps{water: []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}}}
	p := &FishPaint{Loc: "琥珀湖", FishKey: "carp", Mode: "global", Weight: 20, Color: "#fff", DeepMinM: 8}
	if _, _, err := NewService(d).SavePaint(context.Background(), p, "test"); err != nil {
		t.Fatal(err)
	}
	if len(d.queues) != 1 || !strings.Contains(d.queues[0], `"op":"invalidate_fish_paint"`) || !strings.Contains(d.queues[0], "琥珀湖") {
		t.Fatalf("queue: %+v", d.queues)
	}
}

func TestSavePaintWaterCellsFailureWarns(t *testing.T) {
	d := &zoneConfigDeps{waterErr: errors.New("water table locked")}
	p := &FishPaint{Loc: "琥珀湖", FishKey: "carp", Mode: "global", Weight: 20, Color: "#fff", DeepMinM: 8}
	_, warnings, err := NewService(d).SavePaint(context.Background(), p, "test")
	if err != nil || d.saveCalls != 1 {
		t.Fatalf("water failure should not block: err=%v calls=%d", err, d.saveCalls)
	}
	if len(warnings) != 1 || warnings[0].Level != "warn" || !strings.Contains(warnings[0].Message, "水纹读取失败") {
		t.Fatalf("water failure warning: warnings=%+v", warnings)
	}
}

// floorDeps 构造一个涂格态封顶场景：area 鱼 10 格权重各 10，3 格热点，
// hotspotFloorMaxBoost = ClusterMaxBoost(100,30,10) = 3.1。
// cur=3.75 表示"当前已超限"的历史态，用来验证三入口的降档放行口径。
func floorDeps(preview float64, cur float64) *zoneConfigDeps {
	cells := make([][3]int, 0, 10)
	for i := 0; i < 10; i++ {
		cells = append(cells, [3]int{i, 0, 10})
	}
	p := FishPaint{Loc: "loc", FishKey: "fish", Mode: "area", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: true, Cells: cells,
		ZoneCells: [][2]int{{0, 0}, {1, 0}, {2, 0}}}
	return &zoneConfigDeps{paintRows: []FishPaint{p}, previewBoost: preview, curBoost: cur}
}

// TestHotspotFloorMaxBoostFollowsActivitySource 锁定第 4 轮 P4-1：
// 冷格封顶与休眠预算必须共用 activityCellsInScope——auto 涂格优先、涂格空回落深度带、
// band 只看深度带；InDepthBand 空带返回 true，band 无带必须直接返回 0（不放宽）。
func TestHotspotFloorMaxBoostFollowsActivitySource(t *testing.T) {
	ctx := context.Background()
	// 前 3 格深度 2、后 7 格深度 5：宽带覆盖 10 格（640 m²），窄带只覆盖 3 格（192 m²）。
	water := make([]WaterCell, 0, 10)
	for i := 0; i < 10; i++ {
		depth := 5
		if i < 3 {
			depth = 2
		}
		water = append(water, WaterCell{GX: i, GZ: 0, Depth: depth})
	}
	painted := make([][3]int, 0, 10)
	for i := 0; i < 10; i++ {
		painted = append(painted, [3]int{i, 0, 10})
	}
	threeHot := [][2]int{{0, 0}, {1, 0}, {2, 0}}
	bands := [][2]float64{{0, 10}}
	narrowBands := [][2]float64{{0, 3}}
	cases := []struct {
		name      string
		source    string
		cells     [][3]int
		band      [][2]float64
		hot       [][2]int
		want      float64
		wantArea  float64 // 绝对面积（m²），不再用同一函数的派生值自证
		wantWater int     // 惰性取数：涂格优先/空带守卫不应查全图水纹（复审 N4）
	}{
		{"auto+涂格只看涂格", "", [][3]int{{0, 0, 1}, {1, 0, 199}}, nil, [][2]int{{1, 0}}, 1, 2 * CellArea, 0},
		{"band+涂格仍按深度带", ActivitySourceBand, painted, bands, threeHot, 3.1, 10 * CellArea, 1},
		{"auto+涂格空回落深度带", "", nil, bands, threeHot, 3.1, 10 * CellArea, 1},
		{"band+无深度带空带守卫", ActivitySourceBand, painted, nil, threeHot, 0, 0, 0},
		{"auto+涂格十格绝对面积", "", painted, nil, threeHot, 3.1, 10 * CellArea, 0},
		{"band+窄带三格绝对面积", ActivitySourceBand, painted, narrowBands, threeHot, 0, 3 * CellArea, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &FishPaint{Loc: "loc", FishKey: "fish", Mode: "area", Weight: 10,
				Enabled: true, ZoneEnabled: true, ActivitySource: tc.source,
				Cells: tc.cells, DepthBands: tc.band, ZoneCells: tc.hot}
			d := &zoneConfigDeps{water: water}
			got := NewService(d).hotspotFloorMaxBoost(ctx, "loc", p)
			if math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("封顶倍率: got=%v want=%v", got, tc.want)
			}
			// 绝对面积断言：auto 十格 640 m²、band 窄带三格 192 m²，防止两处口径漂移。
			if area := FishActivityArea(p, water); math.Abs(area-tc.wantArea) > 1e-9 {
				t.Fatalf("预算面积: got=%v want=%v", area, tc.wantArea)
			}
			if d.waterCalls != tc.wantWater {
				t.Fatalf("水纹查询次数: got=%d want=%d", d.waterCalls, tc.wantWater)
			}
		})
	}
}

// TestSetBoostFloorAllowsDowngrade 锁定复审 P2-2：三倍率入口共用同一冷格下限判定，
// 且"已超限的配置仍允许往下调"——target 高于封顶但低于当前值时必须放行，否则把鱼锁死。
// 只测 SetBoost 会漂移：SetBoostBase/SetRarity 曾完全绕过封顶校验。
func TestSetBoostFloorAllowsDowngrade(t *testing.T) {
	const cap = 3.1 // ClusterMaxBoost(100,30,10)
	// cur=3.75（>cap）已超限；target=3.5（>cap 但 <cur）→ 三入口都应放行。
	const cur, downgrade = 3.75, 3.5
	if !(downgrade > cap+0.005 && downgrade < cur+0.005) {
		t.Fatalf("测试数据无效：cap=%v cur=%v downgrade=%v", cap, cur, downgrade)
	}
	ctx := context.Background()
	// SetBoost：target 直接用入参。
	d1 := floorDeps(0, cur)
	if err := NewService(d1).SetBoost(ctx, "loc", "fish", downgrade, "test"); err != nil {
		t.Fatalf("SetBoost 降档应放行，实得 %v", err)
	}
	if d1.updateBoostCalls != 1 {
		t.Fatalf("SetBoost 降档未落库，calls=%d", d1.updateBoostCalls)
	}
	// SetBoostBase：target 经 PreviewFishBoost 换算。
	d2 := floorDeps(downgrade, cur)
	if err := NewService(d2).SetBoostBase(ctx, "loc", "fish", 50, "test"); err != nil {
		t.Fatalf("SetBoostBase 降档应放行，实得 %v", err)
	}
	if d2.setBaseCalls != 1 {
		t.Fatalf("SetBoostBase 降档未落库，calls=%d", d2.setBaseCalls)
	}
	// SetRarity：同上；SetRarity(0) 方向不定也走同一比较，不硬拦。
	d3 := floorDeps(downgrade, cur)
	if err := NewService(d3).SetRarity(ctx, "loc", "fish", 0, "test"); err != nil {
		t.Fatalf("SetRarity(0) 降档应放行，实得 %v", err)
	}
	if d3.setRarityCalls != 1 {
		t.Fatalf("SetRarity 降档未落库，calls=%d", d3.setRarityCalls)
	}
}

// TestSetBoostFloorBlocksUpgrade 是上条的对照：target 同时高于封顶与当前值时，
// 三入口都必须拦下，确认共用护栏没有把保护力一起放宽。
func TestSetBoostFloorBlocksUpgrade(t *testing.T) {
	const cur, upgrade = 3.0, 5.0 // cur 合法（<cap 3.1）；target > cap 且 > cur
	ctx := context.Background()
	cases := []struct {
		name string
		run  func(*zoneConfigDeps) error
	}{
		{"SetBoost", func(d *zoneConfigDeps) error {
			return NewService(d).SetBoost(ctx, "loc", "fish", upgrade, "test")
		}},
		{"SetBoostBase", func(d *zoneConfigDeps) error {
			return NewService(d).SetBoostBase(ctx, "loc", "fish", 60, "test")
		}},
		{"SetRarity", func(d *zoneConfigDeps) error {
			return NewService(d).SetRarity(ctx, "loc", "fish", 1, "test")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := floorDeps(upgrade, cur)
			if err := tc.run(d); err == nil {
				t.Fatal("三入口升档越过封顶应被拦，实得放行")
			}
			if d.updateBoostCalls+d.setBaseCalls+d.setRarityCalls != 0 {
				t.Fatal("被拦时不应落库")
			}
		})
	}
}

// TestSetFixedPointsServiceWriteAndClear 锁定复审 P2-3：SetFixedPoints 服务层缺口。
// 写点：落在已有热点半径内被接受，并继承宿主的 radius/shape；
// 清空：传空数组必须向 store 写入空切片（p.FixedPointsProvided 语义，空数组能真正清掉）。
func TestSetFixedPointsRejectsOutsidePoint(t *testing.T) {
	// 无任何宿主热点（半径全 0）时上送任意点：HotspotNearest 返回 -1，
	// 应被越界分支拒绝，错误文案含「越界点」，且绝不写库。
	p := FishPaint{Loc: "loc", FishKey: "fish", Mode: "global", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: true,
		FixedPoints: []FixedPoint{{X: 4, Z: 4, Radius: 0, Source: "manual"}}}
	d := &zoneConfigDeps{paintRows: []FishPaint{p}}
	sv := NewService(d)
	ctx := context.Background()

	_, _, err := sv.SetFixedPoints(ctx, "loc", "fish", []FixedPoint{{GX: 9, GZ: 9}}, "test")
	if err == nil || !strings.Contains(err.Error(), "越界点") {
		t.Fatalf("无宿主越界点应被拒并提示越界点，实得 err=%v", err)
	}
	if d.saveCalls != 0 {
		t.Fatalf("越界点被拒时不应写库，saveCalls=%d", d.saveCalls)
	}

	// 有宿主但点在半径外：X=40,Z=40 距宿主 (4,4) 36 >20。
	host := FixedPoint{X: 4, Z: 4, Radius: 20, Shape: "round", Active: true, Source: "manual"}
	d2 := &zoneConfigDeps{paintRows: []FishPaint{{Loc: "loc", FishKey: "fish", Mode: "global",
		Weight: 10, DeepMinM: 8, Enabled: true, ZoneEnabled: true,
		FixedPoints: []FixedPoint{host}}}}
	sv2 := NewService(d2)
	_, _, err = sv2.SetFixedPoints(ctx, "loc", "fish", []FixedPoint{{GX: 5, GZ: 5, X: 40, Z: 40}}, "test")
	if err == nil || !strings.Contains(err.Error(), "越界点") {
		t.Fatalf("半径外点应被拒并提示越界点，实得 err=%v", err)
	}
	if d2.saveCalls != 0 {
		t.Fatalf("越界点被拒时不应写库，saveCalls=%d", d2.saveCalls)
	}
}

func TestSetFixedPointsServiceWriteAndClear(t *testing.T) {
	// 宿主带休眠/隐藏/站位/来源，验证写点继承这些字段（不只 radius/shape）。
	host := FixedPoint{X: 4, Z: 4, Radius: 20, Shape: "round", Active: true, Source: "manual",
		Dormant: true, Hidden: true, PX: 1.5, PZ: 2.5}
	p := FishPaint{Loc: "loc", FishKey: "fish", Mode: "global", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: true, FixedPoints: []FixedPoint{host}}
	d := &zoneConfigDeps{paintRows: []FishPaint{p}}
	sv := NewService(d)
	ctx := context.Background()

	// 写点落宿主半径内（X=5,Z=4 距中心 1 <20）。
	accepted, _, err := sv.SetFixedPoints(ctx, "loc", "fish", []FixedPoint{{GX: 0, GZ: 0, X: 5, Z: 4}}, "test")
	if err != nil {
		t.Fatalf("写点应成功: %v", err)
	}
	if len(accepted) != 1 {
		t.Fatalf("应接受 1 个点，实得 %d", len(accepted))
	}
	if accepted[0].Radius != host.Radius || accepted[0].Shape != host.Shape {
		t.Fatalf("写点应继承宿主 radius/shape，实得 %+v", accepted[0])
	}
	if !accepted[0].Dormant || !accepted[0].Hidden {
		t.Fatalf("写点应继承宿主 dormant/hidden，实得 %+v", accepted[0])
	}
	if accepted[0].PX != host.PX || accepted[0].PZ != host.PZ {
		t.Fatalf("写点应继承宿主站位 px/pz，实得 %+v", accepted[0])
	}
	if accepted[0].Source != host.Source {
		t.Fatalf("写点应保留宿主 source，实得 %+v", accepted[0])
	}
	if len(d.savedFixedPoints) == 0 || len(d.savedFixedPoints[0]) != 1 {
		t.Fatalf("写点未落库: saved=%+v", d.savedFixedPoints)
	}

	// 清空：空数组 → SaveFishPaint 保存 0 个点（FixedPointsProvided 标记由服务层置位，
	// store 的 reconcileInvisibleCols 见到它不再回填旧点，见 repos_paint_fixedpoints_test.go）。
	_, _, err = sv.SetFixedPoints(ctx, "loc", "fish", []FixedPoint{}, "test")
	if err != nil {
		t.Fatalf("清空应成功: %v", err)
	}
	last := d.savedFixedPoints[len(d.savedFixedPoints)-1]
	if len(last) != 0 {
		t.Fatalf("清空应保存 0 个点，实得 %d", len(last))
	}
}

// TestSetZoneEnabledAppliesBudgetAndFloor 锁定第 3 轮 P3-4：启用热点必须走预算 + 封顶。
// 关闭态的软件几何超预算，启用时应休眠并落库；倍率超封顶则应拒绝且不改 zone_enabled；
// 正常配置启用保持轻量，不产生 slept。
// TestSaveWaterRecomputesBudgets 锁定审核补充 S-1：改水域后活动区变了，
// 必须对本 loc 有几何的鱼重算休眠预算；且只置休眠、不自动唤醒（扩水后仍休眠）。
// TestPersistHotspotDormancyRefreshesActive 锁定审核 N1：改 Dormant/ZoneEnabled 后
// 落库几何必须先 refreshFixedPoints，否则 active 会与 dormant/zone_enabled 自相矛盾。
func TestPersistHotspotDormancyRefreshesActive(t *testing.T) {
	ctx := context.Background()
	p := &FishPaint{Loc: "loc", FishKey: "fish", ZoneEnabled: true,
		FixedPoints:  []FixedPoint{{X: 4, Z: 4, Radius: 30, Active: false, Source: "manual"}},
		SharedPoints: []FixedPoint{{X: 8, Z: 8, Radius: 30, Active: false, Source: "group_shared"}}}
	d := &zoneConfigDeps{}
	if err := NewService(d).persistHotspotDormancy(ctx, "loc", "fish", "test", p); err != nil {
		t.Fatal(err)
	}
	if len(d.fixedPointWrites) != 1 || !d.fixedPointWrites[0][0].Active ||
		len(d.sharedPointWrites) != 1 || !d.sharedPointWrites[0][0].Active {
		t.Fatalf("开启且未休眠的点应落库 active=true: own=%+v shared=%+v", d.fixedPointWrites, d.sharedPointWrites)
	}
	p.FixedPoints[0].Dormant = true
	p.SharedPoints[0].Dormant = true
	if err := NewService(d).persistHotspotDormancy(ctx, "loc", "fish", "test", p); err != nil {
		t.Fatal(err)
	}
	if len(d.fixedPointWrites) != 2 || d.fixedPointWrites[1][0].Active ||
		len(d.sharedPointWrites) != 2 || d.sharedPointWrites[1][0].Active {
		t.Fatalf("休眠点应落库 active=false: own=%+v shared=%+v", d.fixedPointWrites, d.sharedPointWrites)
	}
}

// TestFixedPointsUpperBound 锁定审核 N2：ValidateFixedPoints 与 handler/服务层同判上限，
// 防止误粘贴/恶意请求把单连接库打满。手工在宿主半径内逐点输入不受影响。
func TestFixedPointsUpperBound(t *testing.T) {
	ctx := context.Background()
	p := FishPaint{}
	for i := 0; i <= MaxHotspots; i++ {
		p.FixedPoints = append(p.FixedPoints, FixedPoint{X: 4, Z: 4, Radius: 30})
	}
	if err := p.ValidateFixedPoints(); err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("ValidateFixedPoints 应拒超上限，实得 %v", err)
	}
	_, _, err := NewService(&zoneConfigDeps{}).SetFixedPoints(ctx, "loc", "fish", p.FixedPoints, "test")
	if err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("服务层应拒超上限，实得 %v", err)
	}
}

// TestSetFixedPointsRefreshesActiveAfterBudget 锁定 N1 的整行保存路径：
// SetFixedPoints 不走窄写 helper，预算休眠后整行 upsert 前也必须重算 Active。
func TestSetFixedPointsRefreshesActiveAfterBudget(t *testing.T) {
	ctx := context.Background()
	host := FishPaint{Loc: "loc", FishKey: "fish", Mode: "global", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: true,
		FixedPoints: []FixedPoint{{X: 4, Z: 4, Radius: 30, Shape: "round", Source: "manual"}}}
	d := &zoneConfigDeps{paintRows: []FishPaint{host},
		water: []WaterCell{{GX: 0, GZ: 0, Kind: "river", Depth: 20}}, curBoost: 1}
	var points []FixedPoint
	if err := json.Unmarshal([]byte(`[{"gx":0,"gz":0,"x":4,"z":4}]`), &points); err != nil {
		t.Fatal(err)
	}
	if _, _, err := NewService(d).SetFixedPoints(ctx, "loc", "fish", points, "test"); err != nil {
		t.Fatal(err)
	}
	if len(d.savedFixedPoints) != 1 || len(d.savedFixedPoints[0]) != 1 {
		t.Fatalf("整行保存未发生: %+v", d.savedFixedPoints)
	}
	fp := d.savedFixedPoints[0][0]
	if !fp.Dormant || fp.Active {
		t.Fatalf("预算休眠后整行保存应 active=false,dormant=true，实得 %+v", fp)
	}
}

func TestSaveWaterRecomputesBudgets(t *testing.T) {
	ctx := context.Background()
	twoCells := []WaterCell{
		{GX: 0, GZ: 0, Kind: "river", Depth: 20},
		{GX: 1, GZ: 0, Kind: "river", Depth: 20},
	}
	oneCell := []WaterCell{{GX: 0, GZ: 0, Kind: "river", Depth: 20}}
	// 半径 5 圆热点 ≈78.5 m²，倍率 1：2 格水域 128 m² 不休眠，缩到 1 格 64 m² 超预算。
	newFish := func(dormant bool) FishPaint {
		return FishPaint{Loc: "loc", FishKey: "fish", Mode: "global", Weight: 10, DeepMinM: 8,
			Enabled: true, ZoneEnabled: true,
			FixedPoints: []FixedPoint{{X: 4, Z: 4, Radius: 5, Shape: "round", Dormant: dormant, Source: "manual"}}}
	}

	// 缩水：保存后该点被休眠并落库。
	d1 := &zoneConfigDeps{paintRows: []FishPaint{newFish(false)}, curBoost: 1}
	if _, _, err := NewService(d1).SaveWater(ctx, "loc", oneCell, "test"); err != nil {
		t.Fatalf("缩水保存失败: %v", err)
	}
	if len(d1.fixedPointWrites) != 1 || len(d1.fixedPointWrites[0]) != 1 || !d1.fixedPointWrites[0][0].Dormant {
		t.Fatalf("水域缩小后应新增休眠并落库，实得 %+v", d1.fixedPointWrites)
	}
	if d1.fixedPointWrites[0][0].Active {
		t.Fatalf("休眠点落库必须 active=false，不能写出 active:true,dormant:true：%+v", d1.fixedPointWrites[0])
	}

	// 扩水：已休眠的点不会自动唤醒，保持 Dormant=true。
	d2 := &zoneConfigDeps{paintRows: []FishPaint{newFish(true)}, curBoost: 1}
	if _, _, err := NewService(d2).SaveWater(ctx, "loc", twoCells, "test"); err != nil {
		t.Fatalf("扩水保存失败: %v", err)
	}
	if len(d2.fixedPointWrites) != 0 {
		t.Fatalf("不自动唤醒：无新增休眠时不应写热点几何，实得 %+v", d2.fixedPointWrites)
	}

	// 预算充足时不休眠、不写几何（确认不是无条件重算落库）。
	d3 := &zoneConfigDeps{paintRows: []FishPaint{newFish(false)}, curBoost: 1}
	if _, _, err := NewService(d3).SaveWater(ctx, "loc", twoCells, "test"); err != nil {
		t.Fatalf("充足水域保存失败: %v", err)
	}
	if len(d3.fixedPointWrites) != 0 {
		t.Fatalf("预算充足不应写休眠状态，实得 %+v", d3.fixedPointWrites)
	}
}

func TestSetZoneEnabledAppliesBudgetAndFloor(t *testing.T) {
	ctx := context.Background()

	// 1) 超预算：global 鱼 2 格水纹（128 m²）+ 半径 30 圆热点（2827 m²），倍率 3.75，
	// 远超预算 → 启用时应休眠该点并随开关一起落库。
	over := FishPaint{Loc: "loc", FishKey: "fish", Mode: "global", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: false,
		FixedPoints: []FixedPoint{{X: 4, Z: 4, Radius: 30, Shape: "round", Active: false, Source: "manual"}}}
	d1 := &zoneConfigDeps{paintRows: []FishPaint{over},
		water: []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}, {GX: 2, GZ: 1, Kind: "river", Depth: 20}}}
	slept1, err := NewService(d1).SetZoneEnabled(ctx, "loc", "fish", true, "test")
	if err != nil {
		t.Fatalf("超预算启用应成功: %v", err)
	}
	if len(slept1) != 1 || slept1[0].Shared {
		t.Fatalf("超预算应休眠 1 个自身点，实得 %+v", slept1)
	}
	if d1.zoneEnabledWrites != 1 {
		t.Fatalf("启用应写 zone_enabled 一次，实得 %d", d1.zoneEnabledWrites)
	}
	if len(d1.fixedPointWrites) != 1 || len(d1.fixedPointWrites[0]) != 1 || !d1.fixedPointWrites[0][0].Dormant {
		t.Fatalf("休眠状态未随启用落库: %+v", d1.fixedPointWrites)
	}
	if d1.fixedPointWrites[0][0].Active {
		t.Fatalf("启用后休眠点落库必须 active=false: %+v", d1.fixedPointWrites[0])
	}

	// 2) 超封顶：涂格态 cap=3.1，当前倍率 3.75 已超限 → 启用被拒，且 zone_enabled 未被写。
	d2 := floorDeps(0, 3.75)
	d2.paintRows[0].ZoneEnabled = false
	slept2, err := NewService(d2).SetZoneEnabled(ctx, "loc", "fish", true, "test")
	if err == nil || !strings.Contains(err.Error(), "热点倍率上限") {
		t.Fatalf("超封顶启用应被拒并提示上限，实得 err=%v", err)
	}
	if d2.zoneEnabledWrites != 0 {
		t.Fatalf("被拒时不应写 zone_enabled，实得 %d", d2.zoneEnabledWrites)
	}
	if len(slept2) != 0 {
		t.Fatalf("被拒时不应回传 slept: %+v", slept2)
	}

	// 3) 正常配置：无热点几何 → 启用轻量，slept 为空，行为与改动前一致。
	normal := FishPaint{Loc: "loc", FishKey: "fish", Mode: "global", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: false}
	d3 := &zoneConfigDeps{paintRows: []FishPaint{normal}, water: []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}}}
	slept3, err := NewService(d3).SetZoneEnabled(ctx, "loc", "fish", true, "test")
	if err != nil || len(slept3) != 0 || d3.zoneEnabledWrites != 1 {
		t.Fatalf("正常启用应轻量无 slept: err=%v slept=%+v writes=%d", err, slept3, d3.zoneEnabledWrites)
	}

	// 4) 关闭分支：不查配置、不算预算，仅写一开关。
	d4 := &zoneConfigDeps{paintRows: []FishPaint{over}}
	slept4, err := NewService(d4).SetZoneEnabled(ctx, "loc", "fish", false, "test")
	if err != nil || len(slept4) != 0 || d4.paintCalls != 0 || d4.zoneEnabledWrites != 1 {
		t.Fatalf("关闭应轻量: err=%v slept=%+v paintCalls=%d writes=%d", err, slept4, d4.paintCalls, d4.zoneEnabledWrites)
	}

	// 5) 休眠落库失败：先落休眠再开开关，写失败时 zone_enabled 必须保持关闭态（不产生越权）。
	// 独立构造，避免复用 over 时其 FixedPoints 已被前面用例就地标成休眠。
	over5 := FishPaint{Loc: "loc", FishKey: "fish", Mode: "global", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: false,
		FixedPoints: []FixedPoint{{X: 4, Z: 4, Radius: 30, Shape: "round", Active: false, Source: "manual"}}}
	d5 := &zoneConfigDeps{paintRows: []FishPaint{over5},
		water:         []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}, {GX: 2, GZ: 1, Kind: "river", Depth: 20}},
		fixedPointErr: errors.New("休眠落库失败")}
	slept5, err := NewService(d5).SetZoneEnabled(ctx, "loc", "fish", true, "test")
	if err == nil || len(slept5) != 0 || d5.zoneEnabledWrites != 0 {
		t.Fatalf("休眠落库失败不应开开关: err=%v slept=%+v writes=%d", err, slept5, d5.zoneEnabledWrites)
	}
}

// TestSavePaintUsesBandSourceForBudget 锁定第 3 轮 P3-3：ActivitySource 是 json:"-"，
// 请求体带不来；band 口径下必须用旧行/tunable 补齐，预算按深度带而非涂格算。
// 用边界配置区分两种口径：涂格 1 格（64 m²）会休眠，深度带覆盖 3 格（192 m²）不休眠。
func TestSavePaintUsesBandSourceForBudget(t *testing.T) {
	ctx := context.Background()
	water := []WaterCell{
		{GX: 0, GZ: 0, Kind: "river", Depth: 5},
		{GX: 1, GZ: 0, Kind: "river", Depth: 5},
		{GX: 2, GZ: 0, Kind: "river", Depth: 5},
	}
	// 半径 5 圆热点 ≈78.5 m²；倍率 1：按 64 m² 涂格会超预算，按 192 m² 深度带不会。
	pointJSON := `"zone_fixed_points":[{"x":4,"z":4,"radius":5}]`
	oldBase := FishPaint{Loc: "loc", FishKey: "fish", Mode: "area", Weight: 10, DeepMinM: 8,
		Enabled: true, ZoneEnabled: true,
		Cells: [][3]int{{0, 0, 10}}, DepthBands: [][2]float64{{0, 10}},
		FixedPoints: []FixedPoint{{X: 4, Z: 4, Radius: 5, Shape: "round", Active: true, Source: "manual"}}}

	buildReq := func(t *testing.T) FishPaint {
		var req FishPaint
		if err := json.Unmarshal([]byte(`{"loc":"loc","fish_key":"fish","mode":"area","weight":10,
			"zone_enabled":true,"cells":[[0,0,10]],"zone_depth_bands":[[0,10]],`+pointJSON+`}`), &req); err != nil {
			t.Fatal(err)
		}
		if req.ActivitySource != "" {
			t.Fatalf("请求体不应带 ActivitySource，实得 %q", req.ActivitySource)
		}
		return req
	}

	// band：旧行带口径 → 分母按深度带 3 格 192 m² → 不休眠。
	bandOld := oldBase
	bandOld.ActivitySource = "band"
	dBand := &zoneConfigDeps{paintRows: []FishPaint{bandOld}, water: water, curBoost: 1}
	reqBand := buildReq(t)
	sleptBand, _, err := NewService(dBand).SavePaint(ctx, &reqBand, "test")
	if err != nil {
		t.Fatalf("band 保存失败: %v", err)
	}
	if reqBand.ActivitySource != "band" {
		t.Fatalf("SavePaint 未从旧行补齐 band，实得 %q", reqBand.ActivitySource)
	}
	if len(sleptBand) != 0 {
		t.Fatalf("band 按深度带 192 m² 不应休眠，实得 %+v", sleptBand)
	}

	// auto：旧行空口径（等价于 auto）→ 分母按涂格 1 格 64 m² → 休眠，确认原行为未变。
	dAuto := &zoneConfigDeps{paintRows: []FishPaint{oldBase}, water: water, curBoost: 1}
	reqAuto := buildReq(t)
	sleptAuto, _, err := NewService(dAuto).SavePaint(ctx, &reqAuto, "test")
	if err != nil {
		t.Fatalf("auto 保存失败: %v", err)
	}
	if len(sleptAuto) != 1 {
		t.Fatalf("auto 按涂格 64 m² 应休眠 1 点，实得 %+v", sleptAuto)
	}
}

// TestSetFixedPointsKeepsExplicitOrigin 锁定第 3 轮 P3-1：坐标语义只认 XPresent/ZPresent。
// 宿主热点在 (0,0) 时，显式提交的 {x:0,z:0} 必须保留为原点，缺 x/z 的输入才回推格心 (4,4)。
// 入参必须走 json.Unmarshal，否则标志位不会被置上（直接构造结构体无法复现本 bug）。
func TestSetFixedPointsKeepsExplicitOrigin(t *testing.T) {
	host := FixedPoint{X: 0, Z: 0, GX: 0, GZ: 0, Radius: 50, Shape: "round", Active: true, Source: "manual"}
	base := func() *zoneConfigDeps {
		return &zoneConfigDeps{paintRows: []FishPaint{{Loc: "loc", FishKey: "fish", Mode: "global",
			Weight: 10, DeepMinM: 8, Enabled: true, ZoneEnabled: true,
			FixedPoints: []FixedPoint{host}}}}
	}
	ctx := context.Background()

	// 显式原点：{"x":0,"z":0} → XPresent/ZPresent=true，坐标原样保留。
	var explicit []FixedPoint
	if err := json.Unmarshal([]byte(`[{"gx":0,"gz":0,"x":0,"z":0}]`), &explicit); err != nil {
		t.Fatal(err)
	}
	if !explicit[0].XPresent || !explicit[0].ZPresent {
		t.Fatalf("json.Unmarshal 未置坐标标志位: %+v", explicit[0])
	}
	d := base()
	got, _, err := NewService(d).SetFixedPoints(ctx, "loc", "fish", explicit, "test")
	if err != nil {
		t.Fatalf("显式原点写点失败: %v", err)
	}
	if len(got) != 1 || got[0].X != 0 || got[0].Z != 0 {
		t.Fatalf("显式 (0,0) 被改写，实得 %+v", got)
	}
	if len(d.savedFixedPoints) == 0 || len(d.savedFixedPoints[0]) != 1 ||
		d.savedFixedPoints[0][0].X != 0 || d.savedFixedPoints[0][0].Z != 0 {
		t.Fatalf("落库的显式原点被改写: %+v", d.savedFixedPoints)
	}

	// 缺坐标：不带 x/z → 逐轴回推格心 ((0+0.5)*8=4, (0+0.5)*8=4)。
	var missing []FixedPoint
	if err := json.Unmarshal([]byte(`[{"gx":0,"gz":0}]`), &missing); err != nil {
		t.Fatal(err)
	}
	if missing[0].XPresent || missing[0].ZPresent {
		t.Fatalf("无 x/z 时标志位应为 false: %+v", missing[0])
	}
	d2 := base()
	got2, _, err := NewService(d2).SetFixedPoints(ctx, "loc", "fish", missing, "test")
	if err != nil {
		t.Fatalf("缺坐标写点失败: %v", err)
	}
	if len(got2) != 1 || got2[0].X != 4 || got2[0].Z != 4 {
		t.Fatalf("缺 x/z 应回推格心 (4,4)，实得 %+v", got2)
	}
}

func TestRecomputeGroupSharedLoadsPaintOnce(t *testing.T) {
	// 三个同科成员，各自带一个激活热点，验证重算时整表只加载一次、
	// cells 已预传时不再逐成员查全图水纹。
	rows := make([]FishPaint, 0, 3)
	for i, key := range []string{"carp", "bream", "roach"} {
		rows = append(rows, FishPaint{
			Loc: "琥珀湖", FishKey: key, Group: "cyprinidae",
			Mode: "global", Weight: 10, DeepMinM: 8, ZoneEnabled: true,
			FixedPoints: []FixedPoint{{X: float64(4 + i*8), Z: 4, Radius: 10}},
		})
	}
	d := &zoneConfigDeps{paintRows: rows, water: []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}}}
	sv := NewService(d)
	cells := []WaterCell{{GX: 1, GZ: 1, Kind: "river", Depth: 20}}
	sv.recomputeGroupShared(context.Background(), "琥珀湖", "cyprinidae", "test", cells, nil)
	if d.paintCalls != 1 {
		t.Fatalf("整表加载 %d 次，期望 1 次（改前为 1+k）", d.paintCalls)
	}
	if d.waterCalls != 0 {
		t.Fatalf("水纹查询 %d 次，cells 已传入时期望 0 次", d.waterCalls)
	}
}
