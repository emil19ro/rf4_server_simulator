package gameserver

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"rf4server/internal/proto"
	"rf4server/internal/store"
)

func TestTopwaterStrikeQuery(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	const uid = 1000001
	if _, err := db.EnsureProfile(t.Context(), uid); err != nil {
		t.Fatal(err)
	}
	setBaitRuleSwitch(t, s, "1")
	for _, key := range []string{"fish_weight_cap", "hook_entry_cap", "fish_weather_enabled", "fish_distribution_enabled", "bite_gate_enabled", "fish_ecology_enabled"} {
		setBaitRuleTunable(t, s, key, "0")
	}
	setBaitRuleTunable(t, s, "bait_exact_only", "1")
	for _, tc := range []struct {
		bait, action, label string
		layer               float64
	}{
		{"plug_w_2374", "steady", "路亚·表水收线", lureSurfaceLayer},
		{"hjig_2847", "jig", "路亚·阶梯", .5},
	} {
		req := FishQueryRequest{UID: uid, Fish: "bp_bass", Map: "level_019_american_pond", Bait: tc.bait, RigType: 5}
		result, err := s.QueryFish(t.Context(), req)
		if err != nil || len(result.Plans) != 1 {
			t.Fatalf("%s 查鱼无计划: %+v err=%v", tc.bait, result, err)
		}
		p := result.Plans[0]
		reply := formatFishQueryReply("眼点丽鱼", result)
		if p.Action != tc.action || p.LureLayer != tc.layer || !strings.Contains(reply, tc.label) {
			t.Errorf("%s 推荐动作或水层错误: %s, %g, %s", tc.bait, p.Action, p.LureLayer, reply)
		}
	}
	for _, tc := range []struct {
		rule fishBaitRule
		typ  int64
		want string
	}{
		{fishBaitRule{}, 10, "steady"},
		{fishBaitRule{needJig: true}, 5, "jig"},
		{fishBaitRule{needJig: true, jigOrTopwater: true}, 10, "jig"},
		{fishBaitRule{needDrift: true}, 5, "drift"},
		{fishBaitRule{jigOrMotion: true}, 5, "jig"},
	} {
		if _, got, _ := fishQueryMotion(5, tc.rule, tc.typ); got != tc.want {
			t.Errorf("表水查鱼忽略了钓法要求: %+v got=%s", tc, got)
		}
	}
}

// 严格清单里已有三款犬步饵，但正常收线没有 Jig 位。两种模式都应让
// 它们进入原有饵效评分，不能借同组的另一款饵绕过动作、禁饵或清单限制。
func TestTopwaterStrikePeacockRetrieve(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	now := time.Now()
	const loc = "埃尔克湖"
	const walker = "plug_w_2374"
	check := func(want bool, mask uint32, surface bool, ids ...string) {
		t.Helper()
		st := &FishState{RigType: 5, LureMotionMask: mask, LureTickAt: now, LureAtSurface: surface, Bait: ids[0]}
		c := s.baitFirstContext(st, loc, now, fishingWeather{})
		keys, weights := s.filterFishBaitSet(loc, ids, []string{"bp_bass"}, []float64{1}, now, c)
		if got := len(keys) == 1 && weights[0] > 0; got != want {
			t.Errorf("眼点丽鱼 %v mask=%#x surface=%t 判定 %v，期望 %t", ids, mask, surface, keys, want)
		}
	}
	for _, exact := range []string{"0", "1"} {
		setBaitRuleTunable(t, s, "bait_exact_only", exact)
		check(true, 0x500, true, walker)
		check(true, 0x400, true, "hm_walker_65f_005_lq")
		check(true, 0x410, true, "topwater_1234")
		check(false, 0x500, false, walker)
		check(false, 0x420, true, walker)
		check(false, 0x1000, true, walker)
		check(false, 0x500, true, walker, "hjig_2847")
		check(false, 0x500, true, walker, "unknown_bait")
		check(false, 0x500, true, "hjig_2847")
		check(true, lureMotionJigBit, false, "hjig_2847")
		check(true, 0, false, walker) // 缺报文仍按原规则保持中性
	}
	check(false, 0x500, true, "plug_w_2369") // 未列入精确清单
	setBaitRuleTunable(t, s, "bait_exact_only", "0")
	ov := store.FishBaitOverride{FishZh: "眼点丽鱼", Allow: []string{"X-Walker F100-07"}, Condition: "使用拟饵时须出现“jig阶梯”", Enabled: true}
	if err := db.SaveFishBaitOverride(t.Context(), ov, "test"); err != nil {
		t.Fatal(err)
	}
	s.invalidateBaitOverrides()
	check(false, 0x500, true, walker)
}

func TestTopwaterStrikeRodEvidence(t *testing.T) {
	now := time.Now()
	for _, rig := range []int64{0, 1, 5, 12, 50, 54, 55} {
		st := &FishState{RigType: rig, LureAtSurface: true, LureTickAt: now}
		if got := st.surfaceBiteLocked(now.Add(lureTickStale)); got != (rig == 5) {
			t.Errorf("钓组 %d 表水证据=%t", rig, got)
		}
		st.LureTickAt = time.Time{}
		if st.surfaceBiteLocked(now) {
			t.Errorf("钓组 %d 使用了无上报时间的坐标", rig)
		}
	}
}

// 期望值独立于服务端选择逻辑。用静态库枚举，保证没列出的鱼不会
// 因共用 n.pike、perch 或 e.chub 等曲线池而获得同样的扑饵动作。
func expectedTopwaterStrikes() map[string][4]float64 {
	expected := map[string][4]float64{}
	for _, g := range []struct {
		species string
		seconds [4]float64
	}{
		{"n.pike taimen kijuch asp", [4]float64{.30, .50, .30, .50}},
		{"lm_b_bass sm_bass sp_bass bp_bass s_bass hs_bass e.chub riv_brown_trout riv_rb_trout mikija", [4]float64{.20, .40, .14, .25}},
		{"wh_bass chan_m gorbusha keta a_grayling os_grayling zs_grayling onkor_mg", [4]float64{.15, .30, .08, .14}},
		{"perch a_char malma kunja lenok_o lenok_t sgar a_salmon", [4]float64{.35, .65, 0, 0}},
		{"b_gill s.orfe", [4]float64{.12, .24, 0, 0}},
	} {
		for _, key := range strings.Fields(g.species) {
			expected[key] = g.seconds
		}
	}
	return expected
}

func TestTopwaterStrikesAcrossRoster(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	expected := expectedTopwaterStrikes()
	samples := fightSamples(t, s)
	var strikes, rolls int
	for _, sample := range samples {
		key := sample.key
		f := &RolledFish{FishGUID: newFishGUID(), Species: key, WeightG: sample.weights[1], Grade: 2, BaitItem: "topwater_1928",
			QualBait: qualificationBait{ID: "topwater_1928", Cat: 17, LureType: 5, SmallTopwater: true}}
		packet := func() *proto.Value {
			return rigRequestTree(t, proto.Guid("11111111111111111111111111111111"), s.buildFish27(f, "", "", 5)).ArgItem(1)
		}
		normal := packet()
		f.SurfaceBite = true
		surface := packet()
		base := len(normal.Field(21).Val.Items)
		curves := surface.Field(21).Val
		times, ok := expected[key]
		want := base
		if ok {
			strikes++
			want++
			delete(expected, key)
			if times[3] > 0 {
				rolls++
				want++
			}
		}
		if curves.ArgCodeStr() != "27" || len(curves.Items) != want {
			t.Fatalf("%s: 表水动作数 %d，期望 %d", key, len(curves.Items), want)
		}
		for i, r := range curves.Items[base:] {
			id, scale := uint32(105), 1.
			if i == 1 {
				id, scale = 306, .01
			}
			if r.TypeID != 26 || len(r.Fields) != 19 || r.Fields[0].U32() != id || r.Fields[15].U32() != uint32(100+i) ||
				r.Fields[16].U32() != 1 || r.Fields[17].U32() != 1 || r.Fields[18].U32() != 1 || f32At(r, 1) != 1 ||
				math.Abs(f32At(r, 2)*scale-times[2*i]) > 1e-5 || math.Abs(f32At(r, 3)*scale-times[2*i+1]) > 1e-5 {
				t.Fatalf("%s: %d 扑饵行不符，时长 %g..%g", key, id, f32At(r, 2)*scale, f32At(r, 3)*scale)
			}
			if id == 105 && (f32At(r, 4) <= 0 || f32At(r, 4) > f32At(r, 5)) {
				t.Fatalf("%s: 无效扑咬速度", key)
			}
			var source *proto.Value
			for _, candidate := range curves.Items[:base] {
				if (candidate.Fields[0].U32() < 200) == (id < 200) && candidate.Fields[15].U32() >= r.Fields[15].U32() {
					t.Fatalf("%s: %d 优先级未超过原有同阶段动作", key, id)
				}
				if candidate.Fields[0].U32() == id && (source == nil || f32At(candidate, 1) > f32At(source, 1)) {
					source = candidate
				}
			}
			if source == nil || f32At(r, 8) != f32At(source, 8) || f32At(r, 9) != f32At(source, 9) {
				t.Fatalf("%s: %d 额外抬高或降低张力", key, id)
			}
		}
		curves.Items = curves.Items[:base]
		if !reflect.DeepEqual(normal, surface) {
			t.Fatalf("%s: 除限次开场外的判鱼对象被改写", key)
		}
	}
	if len(expected) != 0 {
		t.Fatalf("名册缺少鱼种: %v", expected)
	}
	t.Logf("名册 %d，表水咬口 %d，含优先翻水 %d，沿用原动作 %d", len(samples), strikes, rolls, len(samples)-strikes)
}

func TestTopwaterStrikeBait(t *testing.T) {
	for _, tc := range []struct {
		species, id string
		cat, typ    int64
		want        bool
	}{
		{"n.pike", "plug_w_2369", 17, 5, true},
		{"n.pike", "poppers_586", 17, 5, true},
		{"taimen", "popper_2582", 17, 10, true},
		{"kunja", "popper_2582", 17, 10, true},
		{"perch", "popper_2582", 17, 0, false},
		{"kijuch", "hm_walker_65f_001_lq", 17, 0, true},
		{"sm_bass", "hm_popper_65f_001_lq", 17, 0, true},
		{"perch", "popper_2582", 17, 10, false},
		{"n.pike", "poppers_x", 17, 4, false},
		{"n.pike", "topwater_x", 17, 17, false},
		{"taimen", "poppers_x", 27, 0, false},
		{"n.pike", "spoon_x", 17, 2, false},
		{"n.pike", "", 0, 0, false},
		{"n.pike", "", 17, 5, false},
		{"unregistered", "topwater_1928", 17, 5, false},
	} {
		f := &RolledFish{Species: tc.species, SurfaceBite: true, QualBait: qualificationBait{ID: tc.id, Cat: tc.cat, LureType: tc.typ}}
		if got := f.topwaterStrike().biteMax > 0; got != tc.want {
			t.Errorf("%+v: got %t", tc, got)
		}
		f.BaitItem = "other_hook_bait"
		if f.topwaterStrike().biteMax != 0 {
			t.Errorf("%+v: 其他饵不能继承表水动作", tc)
		}
	}
	s, _ := newRigTestServer(t)
	setBaitRuleTunable(t, s, "fight_curves_fixture", "1")
	f := &RolledFish{Species: "taimen", SurfaceBite: true, QualBait: qualificationBait{ID: "popper_2582", Cat: 17, LureType: 10}}
	if !reflect.DeepEqual(s.buildFightCurvesForFish(f, 10), s.buildFightCurves("taimen", 10)) {
		t.Fatal("表水动作污染了诊断对照曲线")
	}
}

// 对每款商品饵和自制饵用正式挂载解析并往返存档，以判鱼的 SizeCM 独立核对。
// 资格任务使用另一项属性，不能据此把 10cm 的 X-Walker 认成小饵。
func TestTopwaterStrikeLureCatalog(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	rows, err := db.SQL.QueryContext(t.Context(), `SELECT item_id FROM item_def
		WHERE category=17 AND json_extract(attrs_json,'$.mbemakijdeh') IN (5,10) ORDER BY item_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	samples, expected := fightSamples(t, s), expectedTopwaterStrikes()
	mouse := strings.Fields("n.pike taimen kijuch mikija lenok_o lenok_t a_char malma kunja keta gorbusha")
	small := strings.Fields("b_gill s.orfe onkor_mg a_grayling os_grayling zs_grayling")
	var smallCount, mouseCount int
	for _, id := range ids {
		attr, ok := s.loadLureAttributes(t.Context(), id)
		if !ok {
			t.Fatalf("无法读取表水饵 %s", id)
		}
		if attr.TypeID == 10 {
			mouseCount++
		} else if attr.SizeCM <= 4 {
			smallCount++
		}
		lure, err := s.CreateItem(t.Context(), 1000001, id, "backpack", 1)
		if err != nil {
			t.Fatal(err)
		}
		f := &RolledFish{BaitGUIDs: lure.GUID, BaitItem: id, SurfaceBite: true}
		f.QualBait = s.qualificationMountedBait(t.Context(), f)
		f = rolledFishFromStore(rolledFishToStore(f))
		for _, sample := range samples {
			f.Species = sample.key
			_, want := expected[sample.key]
			if attr.TypeID == 10 {
				want = slices.Contains(mouse, sample.key)
			} else if slices.Contains(small, sample.key) {
				want = attr.SizeCM > 0 && attr.SizeCM <= 4
			}
			if (f.topwaterStrike().biteMax > 0) != want {
				t.Fatalf("%s 对 %s 的表水饵判定不符: %+v", sample.key, id, f.QualBait)
			}
		}
	}
	if smallCount == 0 || mouseCount == 0 || len(ids) <= smallCount+mouseCount {
		t.Fatal("静态库未覆盖所有表水饵组")
	}
	t.Logf("%d 款表水饵（小饵 %d，大型仿生饵 %d）× %d 种鱼，共 %d 组", len(ids), smallCount, mouseCount, len(samples), len(ids)*len(samples))
}

// 用同一尾已判中的鱼对比首次推送、未确认重推和已中钩恢复。
func TestTopwaterStrikePendingPush(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	const uid = int64(1000001)
	lure, err := s.CreateItem(t.Context(), uid, "plug_w_2369", "backpack", 1)
	if err != nil {
		t.Fatal(err)
	}
	sess := newProbeSess(s)
	st := s.stateFor(uid)
	now := time.Now()
	st.mu.Lock()
	st.CastActive, st.RigType, st.LureTickAt, st.LureAtSurface = true, 5, now, true
	st.GearGuid = "11111111111111111111111111111111"
	f := &RolledFish{Species: "asp", Grade: 2, WeightG: 1750, LengthM: .5, FishGUID: newFishGUID(), HookGUID: newFishGUID(), BaitGUIDs: lure.GUID, BaitsKnown: true, BaitItem: lure.ItemID}
	s.prepareBiteHitLocked(uid, sess, st, f, now, 0, false, 0x500, fishRollContext{})
	st.mu.Unlock()
	if !f.SurfaceBite || f.QualBait.LureType != 5 {
		t.Fatalf("未快照实际 X-Walker 咬口: %+v", f)
	}
	_, base := s.fightCurvePoolFor(f.Species)
	restored := st
	for i, confirmed := range []bool{false, false, true} {
		if confirmed {
			restored.mu.Lock()
			restored.Pending.HookConfirmed = true
			restored.mu.Unlock()
		}
		if i > 0 {
			stored, err := db.LoadFishingState(t.Context(), uid)
			if err != nil || stored == nil || stored.Pending == nil || !stored.Pending.SurfaceBite || stored.Pending.HookConfirmed != confirmed {
				t.Fatalf("咬口快照未保存: %v %v", stored, err)
			}
			restored = s.newFishState(uid, stored)
		}
		conn, peer := cleanupTestTunnel(t, "topwater-repush")
		session := registerBiteTestSession(t, s, uint64(610+i), conn)
		got := receiveTestPush(peer, 14, 14)
		s.pushPendingBite(session, restored, restored.Pending, restored.GearGuid, restored.castGeneration)
		select {
		case env := <-got:
			if env == nil {
				t.Fatal("未收到判鱼推送")
			}
			fish := decodeTreeValue(t, s, env.Body).ArgItem(1)
			want := len(base) + 2
			if confirmed {
				want = len(base)
			}
			if fish.Field(0).Hex != f.FishGUID || fish.Field(23).Hex != f.HookGUID || len(fish.Field(21).Val.Items) != want {
				t.Fatalf("重推 %d 丢失鱼、钩或开场动作，期望 %d 行", i, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("14/14 超时")
		}
		session.Close("test_finished")
	}
}
