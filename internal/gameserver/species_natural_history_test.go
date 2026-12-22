package gameserver

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"rf4server/internal/ecology/baitfirst"
	"rf4server/internal/proto"
	"rf4server/internal/store"
)

func naturalTestFightObject(t *testing.T, s *Server, f *RolledFish) *proto.Value {
	t.Helper()
	return rigRequestTree(t, proto.Guid("11111111111111111111111111111111"),
		s.buildFish27(f, "", "", 12)).ArgItem(1)
}

func naturalTestFightRow(f *proto.Value, id, priority uint32) *proto.Value {
	var longest *proto.Value
	for _, row := range f.Field(21).Val.Items {
		if row.Fields[0].U32() == id && row.Fields[15].U32() == priority &&
			(longest == nil || f32At(row, 3) > f32At(longest, 3)) {
			longest = row
		}
	}
	return longest
}

func TestNaturalFightPushUsesFishSizeAndBiteLayer(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	f := &RolledFish{FishGUID: newFishGUID(), Species: "carp", WeightG: 1500, Grade: 2, FightBiteLayer: .25}
	shallow := naturalTestFightObject(t, s, f)
	start := naturalTestFightRow(shallow, 302, 100)
	run := naturalTestFightRow(shallow, 302, 0)
	back := naturalTestFightRow(shallow, 301, 0)
	if start == nil || run == nil || back == nil ||
		f32At(start, 6) <= f32At(start, 7) || f32At(start, 3) > 1.5 ||
		f32At(start, 6) <= f32At(back, 6) || f32At(back, 3) > 2.25 {
		t.Fatal("浅层鲤鱼应有一次下冲、持续下潜和减力回游")
	}
	f.FightBiteLayer = .93
	bottom := naturalTestFightObject(t, s, f)
	turn := naturalTestFightRow(bottom, 304, 100)
	if turn == nil || naturalTestFightRow(bottom, 302, 100) != nil ||
		f32At(turn, 6) <= f32At(turn, 7) || f32At(turn, 3) > 1.5 ||
		f32At(naturalTestFightRow(bottom, 302, 0), 1) >= f32At(run, 1) ||
		f32At(shallow, 8) != f32At(bottom, 8) || f32At(bottom, 8) != f32At(turn, 9) {
		t.Fatal("贴底鲤鱼应先横逃、减少下潜权重，且保留张力上限")
	}
	f.WeightG = 18000
	large := naturalTestFightObject(t, s, f)
	largeTurn := naturalTestFightRow(large, 304, 100)
	if largeTurn == nil || f32At(largeTurn, 4) <= f32At(turn, 4) ||
		f32At(naturalTestFightRow(large, 302, 0), 3) <= f32At(naturalTestFightRow(bottom, 302, 0), 3) ||
		f32At(large, 5) <= f32At(bottom, 5) || f32At(large, 8) <= f32At(bottom, 8) {
		t.Fatal("大鲤鱼应维持更久，且继续按原方式增加耐力和张力")
	}

	pull := s.fishFightPullFor(f)
	_, _, _, diagnosticMax := s.fightCurveDebugFor(f, pull, s.fishFightProfileFor(f))
	var encodedMax float64
	for _, row := range large.Field(21).Val.Items {
		encodedMax = max(encodedMax, f32At(row, 8), f32At(row, 9))
	}
	if math.Abs(diagnosticMax-encodedMax) > 1e-5*pull {
		t.Fatalf("诊断最大张力 %g，14/14 实际 %g", diagnosticMax, encodedMax)
	}

	encode := func(f *RolledFish) []byte {
		t.Helper()
		raw, err := proto.EncodeValue(s.buildFish27(f, "", "", 12), s.Table())
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw, err := json.Marshal(rolledFishToStore(f))
	if err != nil {
		t.Fatal(err)
	}
	var reloaded store.FishingFish
	if err := json.Unmarshal(raw, &reloaded); err != nil {
		t.Fatal(err)
	}
	if got := rolledFishFromStore(&reloaded); got.FightBiteLayer != .93 || !bytes.Equal(encode(f), encode(got)) {
		t.Fatal("同一尾鱼存档再推时发了不同的曲线")
	}
	var legacy store.FishingFish
	if err := json.Unmarshal([]byte(`{"species":"carp","weight_g":18000,"grade":2}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if old := rolledFishFromStore(&legacy); old.FightBiteLayer != 0 ||
		naturalTestFightRow(naturalTestFightObject(t, s, old), 302, 100) == nil {
		t.Fatal("旧存档缺少咬钩层时应使用鱼种的常规开场")
	}
	setBaitRuleTunable(t, s, "fight_legacy_model", "1")
	if naturalTestFightRow(naturalTestFightObject(t, s, f), 302, 100) == nil {
		t.Fatal("旧搏鱼对照模式应继续使用原池开场")
	}
}

func TestNaturalFightBiteLayerFromCurrentCast(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	setBaitRuleTunable(t, s, "marine_layer_enabled", "1")
	now := time.Unix(1797800000, 0)
	for _, tc := range []struct {
		name string
		st   *FishState
		f    RolledFish
		want float64
	}{
		{"bottom", &FishState{RigType: 12}, RolledFish{}, .93},
		{"float without bathymetry", &FishState{RigType: 1, DepthCM: 300}, RolledFish{DepthCM: 300}, 0},
		{"lure", &FishState{RigType: 5, LureLayer: .61, LureLayerAt: now}, RolledFish{}, .61},
		{"lure stale", &FishState{RigType: 5, LureLayer: .61, LureLayerAt: now.Add(-4 * time.Second)}, RolledFish{}, 0},
		{"lure future", &FishState{RigType: 5, LureLayer: .61, LureLayerAt: now.Add(time.Second)}, RolledFish{}, 0},
		{"topwater", &FishState{RigType: 5, LureLayer: .61, LureLayerAt: now}, RolledFish{SurfaceBite: true}, lureSurfaceLayer},
		{"sea", &FishState{RigType: 55, MarineLayerSeen: true, MarineLayer: .88}, RolledFish{}, .88},
		{"sea without evidence", &FishState{RigType: 55}, RolledFish{DepthCM: 40000}, 0},
	} {
		if got := s.fightBiteLayerLocked(tc.st, &tc.f, now); got != tc.want {
			t.Errorf("%s 中鱼层 %g，期望 %g", tc.name, got, tc.want)
		}
	}
}

func TestNaturalHistoryLayersAndRealHookFood(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	ctx := t.Context()
	for id, want := range map[string]string{
		"corn": "plant", "fish_pieces": "fish", "baitfrog": "fish", "fb_mussel": "shell",
		"crawfish_meat": "invert", "muckworm": "invert", "boils_hvz_am15": "",
		"crn_cb_mfc": "", "plug_w_2374": "",
	} {
		b, ok := s.loadRuleBait(ctx, id)
		if !ok || naturalHookFood(b) != want {
			t.Errorf("静态物品 %s 的食物族 = %s，期望 %s", id, naturalHookFood(b), want)
		}
	}
	bottom := fishRollContext{rigType: 12}
	float := fishRollContext{rigType: 1, depthCM: 90, measuredWaterDepthM: 5}
	lure := fishRollContext{rigType: 5, lureLayer: .18}
	marine := fishRollContext{rigType: 51, marineLayerKnown: true, marineLayer: .93}
	for _, tc := range []struct {
		key           string
		better, worse fishRollContext
	}{
		{"carp", bottom, float},
		{"asp", lure, bottom},
		{"halibut_w", marine, fishRollContext{rigType: 51, marineLayerKnown: true, marineLayer: .18}},
	} {
		a, b := s.fishLayerWeight(ctx, tc.key, tc.better), s.fishLayerWeight(ctx, tc.key, tc.worse)
		if a <= 1.25*b || b <= 0 {
			t.Errorf("%s 对口层 %g，偏离层 %g", tc.key, a, b)
		}
	}
	c := fishRollContext{rigType: 12, baits: []string{"corn", "muckworm"},
		baitScores: map[string]baitScores{"g_carp": {eligible: []string{"muckworm"}}}, cache: newFishingRollCache()}
	if got := s.naturalHookWeight(ctx, c, "g_carp", nil); got != 1 {
		t.Fatal("关闭生态后天然食物因子应中性")
	}
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "1")
	if got := s.naturalHookWeight(ctx, c, "g_carp", nil); got != 1.02 {
		t.Fatalf("被该钩位规则过滤的玉米不能替蚯蚓加分，实际 %g", got)
	}
	delete(c.baitScores, "g_carp")
	if got := s.naturalHookWeight(ctx, c, "g_carp", nil); got != 1.18 {
		t.Fatalf("草鱼挂玉米应加分，实际 %g", got)
	}
}

func TestNaturalLayerProfileAppliesAcrossEcologyConsumers(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	ctx := t.Context()
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "1")
	setBaitRuleTunable(t, s, "bite_gate_enabled", "1")

	// dace 内置 layer_min=.30，自然习性为表层；开启生态后浅层浮钓不应被旧水层硬门压到地板。
	c := fishRollContext{rigType: 1, depthCM: 10, measuredWaterDepthM: 5, cache: newFishingRollCache()}
	keys, wts := s.applyBiteGates(ctx, []string{"dace"}, []float64{1}, c, s.biteGateConfig(), "")
	if len(keys) != 1 || len(wts) != 1 || wts[0] <= .5 {
		t.Fatalf("生态开启后 dace 表层硬门权重 = %v/%v，期望保留", keys, wts)
	}

	// chimaera 内置 layer_pref=.596，自然习性为近底层；海图习性代理应随生态开启抬高伏击倾向。
	on := s.marineTraits(ctx, "chimaera", fishRollContext{cache: newFishingRollCache()})
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "0")
	off := s.marineTraits(ctx, "chimaera", fishRollContext{cache: newFishingRollCache()})
	if on.ambush <= off.ambush {
		t.Fatalf("生态开启后 chimaera 近底层伏击倾向 %g 未高于旧档案 %g", on.ambush, off.ambush)
	}
}

func TestNaturalHistoryRealBaitsThroughCandidateTables(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	ctx := t.Context()
	const loc = "旧奥斯特罗格湖"
	// 在同一个固定落点比较两个开关状态，消去水层、昼夜等共有倍率。
	byBait := func(key, id string) (ordinary, preselected float64) {
		t.Helper()
		c := fishRollContext{loc: evLocOstrog, rigType: 12, baits: []string{id}, now: weatherTimeAt(12), cache: newFishingRollCache()}
		r := dbFishRoll{s: s, statLoc: loc, c: c, strict: true, keys: []string{key}, wts: []float64{1}}
		if r.applyBaitRules() {
			ordinary = r.wts[0]
		}
		_, _, fromBaitFirst, _, ok := s.baitFirstCandidateTable(ctx, c, loc, neutralFishingSkillBonus())
		if !ok {
			t.Fatal("旧奥名册不可用")
		}
		return ordinary, fromBaitFirst[key].Weight
	}
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "0")
	baseCorn, preCorn := byBait("g_carp", "corn")
	baseFish, preFish := byBait("burbot", "fish_pieces")
	if min(baseCorn, preCorn, baseFish, preFish) <= 0 {
		t.Fatalf("实际首选饵没通过既有规则：草鱼=%.4f/%.4f 江鳕=%.4f/%.4f", baseCorn, preCorn, baseFish, preFish)
	}
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "1")
	for _, tc := range []struct {
		key, bait string
		base, pre float64
	}{
		{"g_carp", "corn", baseCorn, preCorn},
		{"burbot", "fish_pieces", baseFish, preFish},
	} {
		c := fishRollContext{loc: evLocOstrog, rigType: 12, baits: []string{tc.bait}, now: weatherTimeAt(12), cache: newFishingRollCache()}
		s.prepareFishRollRuntime(ctx, &c, loc)
		want := 1.18
		strict, fromBaitFirst := byBait(tc.key, tc.bait)
		env := s.baitFirstDielWeight(ctx, c, tc.key) * s.fishBiteEnvironmentWeightEx(ctx, tc.key, c, false)
		if math.Abs(strict/tc.base-want) > 1e-9 || math.Abs(fromBaitFirst/(tc.pre*env)-want) > 1e-9 {
			t.Errorf("%s 对 %s 的自然食性倍率，普通发鱼 %.4f，饵优先 %.4f，期望 %.4f", tc.key, tc.bait, strict/tc.base, fromBaitFirst/(tc.pre*env), want)
		}
	}
	if normal, first := byBait("g_carp", "fish_pieces"); normal != 0 || first != 0 {
		t.Fatalf("禁饵仍须被两个候选链拒绝，普通=%.4f 饵优先=%.4f", normal, first)
	}
}

func TestNaturalHistoryBaitFirstUsesMountedHook(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	ctx := t.Context()
	const uid = int64(1000001)
	const loc = "旧奥斯特罗格湖"
	rod, _, groups := selectedHookMarineRig(t, s, []string{"corn", "muckworm", "fish_pieces"})
	setBaitRuleSwitch(t, s, "1")
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "1")
	setBaitRuleTunable(t, s, "bait_exact_only", "1")
	st := &FishState{GearGuid: rod, RigType: 59, Loc: evLocOstrog, Bait: "corn"}
	c := s.baitFirstContext(st, st.Loc, weatherTimeAt(12), fishingWeather{})
	if len(c.baitFirstHooks) != 3 {
		t.Fatalf("未从竿实例读出三个真实钩位: %+v", c.baitFirstHooks)
	}
	build := func(c fishRollContext) ([]baitfirst.Candidate, map[string]baitFirstHookCandidate, float64) {
		t.Helper()
		cands, _, m, d, ok := s.baitFirstCandidateTable(ctx, c, loc, neutralFishingSkillBonus())
		if !ok || d <= 0 {
			t.Fatal("预抽无法读取水域候选")
		}
		return cands, m, d
	}
	cands, all, denom := build(c)
	const species = "burbot"
	count := 0
	for _, cand := range cands {
		if cand.FishKey == species {
			count++
		}
	}
	single := c
	single.baitFirstHooks = groups[2:]
	_, fishHook, singleDenom := build(single)
	if count != 1 || all[species].Weight <= 0 || all[species].Weight != fishHook[species].Weight ||
		all[species].Tier != fishHook[species].Tier || denom != singleDenom ||
		!slices.Equal(all[species].hooks, []string{groups[2].hookGUID}) {
		t.Fatalf("江鳕应只受鱼块所在钩位影响：全竿 %+v，鱼块钩 %+v，分母 %g/%g", all[species], fishHook[species], denom, singleDenom)
	}
	pick := baitFirstPickFromPick(baitfirst.Pick{FishKey: species, Good: true}, all)
	c.forcedSpecies, c.forcedHook = pick.Species, pick.HookGUID
	c.forcedBaitGUIDs = slices.Clone(pick.BaitGUIDs)
	f := s.rollFishForRig(ctx, uid, rod, st.Loc, st.Bait, neutralFishingSkillBonus(), c)
	if f == nil || f.Species != species || f.HookGUID != groups[2].hookGUID || f.BaitItem != "fish_pieces" {
		t.Fatalf("预抽落地到了错误的钩或饵：%+v", f)
	}
	// 额外鱼由剩余钩各自抽。主鱼的预抽鱼种和钩位不能延伸到副钩。
	c.biteRoll = func() float64 { return 0 }
	primary := *f
	primary.WeightG = 200 // 留出足够的副钩重量预算。
	more := s.rollExtraFishForRig(ctx, uid, rod, st.Loc, st.Bait, neutralFishingSkillBonus(), c, &primary,
		multiHookConfig{Enabled: true, MaxTotal: 3, BiteProb: 1, BudgetK: 1, SizeDecay: 1})
	if len(more) == 0 {
		t.Fatal("其余挂饵钩位被主鱼的预抽限制阻断")
	}
	for _, extra := range more {
		if extra.HookGUID == f.HookGUID || extra.BaitItem == "fish_pieces" {
			t.Fatalf("额外鱼借用了主鱼的钩或饵：%+v", extra)
		}
	}
	if err := db.SetItemDurability(ctx, groups[2].hookGUID, 0); err != nil {
		t.Fatal(err)
	}
	if f := s.rollFishForRig(ctx, uid, rod, st.Loc, st.Bait, neutralFishingSkillBonus(), c); f != nil {
		t.Fatal("预抽后钩损坏仍从该钩或其它饵派鱼")
	}
}

func TestNaturalHistoryBaitFirstInvalidatesChangedMountedBait(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	const uid = int64(1000001)
	setBaitRuleSwitch(t, s, "0")
	setBiteGateSwitch(t, s, "0")
	setBaitRuleTunable(t, s, "bait_first_roll_enabled", "1")
	setBaitRuleTunable(t, s, "bait_exact_only", "1")
	rod := baitTestRod(t, s)
	hook := mountHookForBaitTest(t, s, rod, 0)
	_, fishPiecesGUID := baitTestMount(t, s, rod, "fish_pieces", 4, 350)
	st := &FishState{GearGuid: rod, RigType: 12, Loc: evLocOstrog, Bait: "fish_pieces", Bonus: neutralFishingSkillBonus()}
	c := s.baitFirstContext(st, st.Loc, weatherTimeAt(12), fishingWeather{})
	_, _, byFish, _, ok := s.baitFirstCandidateTable(t.Context(), c, "旧奥斯特罗格湖", st.Bonus)
	if !ok {
		t.Fatal("预抽无法读取鱼种候选")
	}
	pick := baitFirstPickFromPick(baitfirst.Pick{FishKey: "burbot", Good: true}, byFish)
	if pick.Species != "burbot" || pick.HookGUID != hook || !slices.Equal(pick.BaitGUIDs, []string{fishPiecesGUID}) {
		t.Fatalf("预抽未保存命中钩及其饵实例：%+v", pick)
	}
	_, cornGUID := baitTestMount(t, s, rod, "corn", 4, 350)
	if cornGUID == fishPiecesGUID {
		t.Fatal("替换饵应生成新的装配实例")
	}
	c.forcedSpecies, c.forcedHook = pick.Species, pick.HookGUID
	c.forcedBaitGUIDs = slices.Clone(pick.BaitGUIDs)
	if f := s.rollFishForRig(t.Context(), uid, rod, st.Loc, st.Bait, st.Bonus, c); f != nil {
		t.Fatalf("钩位保留但饵实例已变更时不应发出旧预抽鱼：%s/%s", f.Species, f.BaitItem)
	}
}

func TestNaturalHistoryForcedMixedBaitAttributionUsesAffinity(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	setBaitRuleSwitch(t, s, "0")
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "1")
	setBaitRuleTunable(t, s, "bait_pref_scale", "0")
	c := fishRollContext{
		baits: []string{"corn", "worm_01"}, forcedSpecies: "g_carp",
		baitScores: map[string]baitScores{"g_carp": {eligible: []string{"corn", "worm_01"}}},
	}
	r := &dbFishRoll{s: s, c: c, keys: []string{"g_carp"}, wts: []float64{1}}
	if !r.applyBaitPreferences(t.Context(), "corn") {
		t.Fatal("预抽鱼种无法完成落地评分")
	}
	scores := r.c.baitScores["g_carp"]
	if !slices.Equal(scores.ids, []string{"corn", "worm_01"}) || len(scores.weights) != 2 ||
		!slices.Equal(scores.eligible, []string{"corn", "worm_01"}) {
		t.Fatalf("混挂归属分未保留两款硬门允许的饵：%+v", scores)
	}
	for i, id := range scores.ids {
		bait, ok := s.cachedBaitDefinition(t.Context(), r.c, id)
		if !ok {
			t.Fatalf("缺少饵定义 %s", id)
		}
		want := speciesNaturalHistory["g_carp"].foodAffinity(naturalHookFood(bait))
		if math.Abs(scores.weights[i]-want) > 1e-9 {
			t.Errorf("%s 归属分=%g，期望自然食物亲和度 %g", id, scores.weights[i], want)
		}
	}
	if scores.weights[0] <= scores.weights[1] {
		t.Fatalf("草鱼对植物饵的归属应高于土蚕：%+v", scores)
	}

	// 多个同种饵占多个独立归属槽位，不能因为 ID 相同被折叠。
	duplicate := fishRollContext{
		baits: []string{"corn", "corn", "worm_01"},
		baitScores: map[string]baitScores{"g_carp": {
			ids: []string{"corn", "corn", "worm_01"}, weights: []float64{2, 2, 1},
			eligible: []string{"corn", "worm_01"},
		}},
	}
	s.applyNaturalBaitAttribution(t.Context(), &duplicate, "g_carp")
	duplicateScores := duplicate.baitScores["g_carp"]
	if !slices.Equal(duplicateScores.ids, []string{"corn", "corn", "worm_01"}) || len(duplicateScores.weights) != 3 {
		t.Fatalf("同种饵的独立归属槽位被折叠：%+v", duplicateScores)
	}
	for i, id := range duplicateScores.ids {
		bait, ok := s.cachedBaitDefinition(t.Context(), duplicate, id)
		if !ok {
			t.Fatalf("缺少饵定义 %s", id)
		}
		base := []float64{2, 2, 1}[i]
		want := base * speciesNaturalHistory["g_carp"].foodAffinity(naturalHookFood(bait))
		if math.Abs(duplicateScores.weights[i]-want) > 1e-9 {
			t.Errorf("重复槽位 %d 的归属分=%g，期望 %g", i, duplicateScores.weights[i], want)
		}
	}
}

func TestNaturalHistoryGroundbaitRecipeChangesCandidateWeights(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	ctx := t.Context()
	const uid = int64(1000001)
	const loc = "旧奥斯特罗格湖"
	setBaitRuleTunable(t, s, "groundbait_enabled", "1")
	setBaitRuleTunable(t, s, "fish_ecology_enabled", "1")
	setBaitRuleTunable(t, s, "fish_hunt_enabled", "0")
	for _, deposit := range []struct {
		x         float64
		materials []string
		name      string
	}{
		{100, []string{"mix_groundcrackers", "feedadds_corn", "feedadds_pelets", "aroma_honey"}, "plant"},
		{130, []string{"mix_semolina", "feedadds_bloodworms", "feedadds_casters", "feedadds_clay", "aroma_fishoil"}, "animal"},
		{160, []string{"hvz_pva_material"}, "empty-pva"},
	} {
		s.depositGroundbaitUse(ctx, uid, evLocOstrog, deposit.x, 100, true, 0,
			groundbaitUse{ItemID: "feedcompleted", Units: 7, Materials: deposit.materials}, "feeder", "natural-"+deposit.name)
	}
	// 测量每个落点打窝前后的同一候选权重，保留地图、深度等其余因子。
	growth := func(x float64, key, bait string) (ordinary, first float64) {
		t.Helper()
		c := fishRollContext{loc: evLocOstrog, uid: uid, x: x, z: 100, hasPos: true, rigType: 12,
			baits: []string{bait}, skill: neutralFishingSkillBonus(), now: weatherTimeAt(12), cache: newFishingRollCache()}
		if bait == "baitfrog" {
			c.rigType = 17
		}
		one := func() (float64, float64) {
			cc := c
			s.prepareFishRollRuntime(ctx, &cc, loc)
			r := dbFishRoll{s: s, c: cc, keys: []string{key}, wts: []float64{1}}
			r.applyEnvironment(ctx)
			_, _, byFish, _, _ := s.baitFirstCandidateTable(ctx, cc, loc, cc.skill)
			return r.wts[0], byFish[key].Weight
		}
		setBaitRuleTunable(t, s, "groundbait_enabled", "0")
		o0, f0 := one()
		setBaitRuleTunable(t, s, "groundbait_enabled", "1")
		o1, f1 := one()
		if min(o0, f0, o1, f1) <= 0 {
			t.Fatalf("%s 在 %g 缺少合法候选：%g %g %g %g", key, x, o0, f0, o1, f1)
		}
		if got, want := o1/o0, f1/f0; math.Abs(got-want) > 1e-9 {
			t.Fatalf("%s 的两个判鱼链窝效不一致：%g vs %g", key, got, want)
		}
		return o1 / o0, f1 / f0
	}
	plant, _ := growth(100, "g_carp", "corn")
	animal, _ := growth(130, "g_carp", "corn")
	if plant <= 1.1 || plant <= animal {
		t.Fatalf("草鱼用玉米时应更偏向实际植物配方：植物窝 %.4f 动物窝 %.4f", plant, animal)
	}
	for _, x := range []float64{160, 190} {
		if got, _ := growth(x, "g_carp", "corn"); math.Abs(got-1) > 1e-9 {
			t.Errorf("只有空网或无窝的落点 %g 不应加权：%.4f", x, got)
		}
	}
	if got, _ := growth(100, "n.pike", "baitfrog"); math.Abs(got-1) > 1e-9 {
		t.Errorf("植物窝不应解除狗鱼的掠食冻结：%.4f", got)
	}
}

func TestElkAlligatorGarTakesRealFrog(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	ctx := t.Context()
	setBaitRuleSwitch(t, s, "1")
	for _, exact := range []string{"0", "1"} {
		setBaitRuleTunable(t, s, "bait_exact_only", exact)
		for _, eco := range []string{"0", "1"} {
			setBaitRuleTunable(t, s, "fish_ecology_enabled", eco)
			for _, rig := range []int64{4, 17} {
				c := fishRollContext{loc: evLocElk, rigType: rig, baits: []string{"baitfrog"}, now: weatherTimeAt(12), cache: newFishingRollCache()}
				_, _, byFish, _, ok := s.baitFirstCandidateTable(ctx, c, "埃尔克湖", neutralFishingSkillBonus())
				if !ok || byFish["agar"].Weight <= 0 {
					t.Errorf("鳄雀鳝未进青蛙候选：exact=%s eco=%s rig=%d", exact, eco, rig)
					continue
				}
				c.forcedSpecies = "agar"
				if f := s.rollFishForHook(c.loc, 0, neutralFishingSkillBonus(), c); f == nil || f.Species != "agar" || f.BaitItem != "baitfrog" {
					t.Errorf("鳄雀鳝无法归属青蛙：exact=%s eco=%s rig=%d fish=%+v", exact, eco, rig, f)
				}
			}
		}
	}
}
