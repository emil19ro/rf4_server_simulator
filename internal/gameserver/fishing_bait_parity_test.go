package gameserver

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestBaitRuleLookupParity(t *testing.T) {
	for _, tc := range []struct{ name, builtin, strict string }{
		{"常见拟鲤", "常见拟鲤", "常见拟鲤"},
		{"大西洋鲑", "大西洋鲑鱼", "大西洋鲑"},
		{"大西洋鲑鱼", "大西洋鲑鱼", "大西洋鲑鱼"},
		{"泥鳅", "泥鳅", "泥鳅"},
		{"泥鳅鱼", "泥鳅", "泥鳅鱼"},
		{"\ufeff钓（鮟 鱇）", "钓𩽾𩾌", "钓𩽾𩾌"},
		{"哲罗", "哲罗鱼", "哲罗鱼"},
		{"常见拟鲤鱼", "常见拟鲤", "常见拟鲤"},
		{"常见拟鲤鱼鱼", "", ""},
		{"未收录", "", ""},
		{"", "", ""},
	} {
		check := func(table string, got fishBaitRule, ok bool, want fishBaitRule, key string) {
			t.Helper()
			if ok != (key != "") || !reflect.DeepEqual(got, want) {
				t.Errorf("%s[%q] = %+v, %t, want key %q", table, tc.name, got, ok, key)
			}
		}
		r, ok := lookupFishBaitRule(tc.name)
		check("builtin", r, ok, fishBaitRules[tc.builtin], tc.builtin)
		r, ok = lookupStrictFishBaitRule(tc.name)
		check("strict", r, ok, fishBaitRulesStrict[tc.strict], tc.strict)
	}
}

func TestCleanBaitRuleTerms(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		{nil, []string{}},
		{[]string{"", " \t\n", "\u3000\u00a0"}, []string{}},
		{[]string{"  蚯蚓\t", "", "\u3000A b\u00a0", "　", "蚯蚓", "\ufeff红虫 "}, []string{"蚯蚓", "A b", "蚯蚓", "\ufeff红虫"}},
	} {
		before := slices.Clone(tc.in)
		got := cleanBaitRuleTerms(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("clean(%q) = %#v, want %#v", before, got, tc.want)
		}
		if len(got) > 0 {
			got[0] = "改写"
		}
		if !reflect.DeepEqual(tc.in, before) {
			t.Fatalf("input changed: %q -> %q", before, tc.in)
		}
	}
}

func checkBaitScoreBits(t *testing.T, got, want float64) {
	t.Helper()
	if got != want || math.Float64bits(got) != math.Float64bits(want) {
		t.Fatalf("score = %g (%#x), want %g (%#x)", got, math.Float64bits(got), want, math.Float64bits(want))
	}
}

func TestBaitRuleGateParity(t *testing.T) {
	worm := ruleBait{id: "rule_worm", name: "蚯蚓", category: 27, baitType: 6}
	corn := ruleBait{id: "rule_other", name: "玉米", category: 27, baitType: 10}
	r := fishBaitRule{allow: []string{"蚯蚓"}, bottomOnly: []string{"玉米"}}
	all := fishBaitRule{allow: []string{"蚯蚓", "玉米"}, bottomOnly: r.bottomOnly}
	deny := fishBaitRule{allow: all.allow, deny: []string{"红虫", "玉米"}}
	bottom := fishRollContext{rigType: 12}
	if !baitAllowedByRule(r, worm, nil) || baitAllowedByRule(r, corn, nil) ||
		!baitAllowedByRule(r, corn, []string{"玉米"}) || baitAllowedByRule(fishBaitRule{}, corn, []string{"玉米"}) {
		t.Fatal("allow / active group mismatch")
	}
	if !baitBlockedByRule(r, bottom, worm) || baitBlockedByRule(r, bottom, corn) ||
		baitBlockedByRule(r, fishRollContext{}, worm) || !baitBlockedByRule(deny, bottom, corn) {
		t.Fatal("bottomOnly / deny mismatch")
	}
	pair := []ruleBait{worm, corn}
	for _, tc := range []struct {
		name  string
		r     fishBaitRule
		baits []ruleBait
		rig   int64
		want  float64
	}{
		{"empty allow", fishBaitRule{}, pair, 0, 0},
		{"empty baits", all, nil, 0, 0},
		{"unlisted second bait", r, pair, 0, 0},
		{"denied second bait", deny, pair, 0, 0},
		{"bottom excludes worm", all, pair, 12, 0},
		{"both allowed", all, pair, 0, 1.3549725},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := strictBaitScore(tc.r, tc.baits, fishRollContext{rigType: tc.rig}, "rules-test", "c.roach", 23)
			if ok != (tc.want > 0) {
				t.Fatalf("strict accepted = %t", ok)
			}
			checkBaitScoreBits(t, got, tc.want)
		})
	}
}

func TestBiteGateDietScoreParity(t *testing.T) {
	s := &Server{}
	cfg := biteGateConfig{dietMin: .25, dietFloor: .05}
	worm := ruleBait{name: "蚯蚓", category: 27, baitType: 6}
	corn := ruleBait{name: "玉米", category: 27, baitType: 10}
	one, pair := []ruleBait{worm}, []ruleBait{worm, corn}
	allow := fishBaitRule{allow: []string{"红虫", "蚯蚓"}}
	deny := fishBaitRule{allow: allow.allow, deny: []string{"红虫", "玉米"}}
	bottom := fishBaitRule{allow: allow.allow, bottomOnly: []string{"玉米"}}
	for _, tc := range []struct {
		name             string
		baits            []ruleBait
		r                fishBaitRule
		rig              int64
		worm, plant      float64
		companion, local int // 证据所在的饵位，从 1 开始，0 表示无
		want             float64
	}{
		{"no tickets", one, fishBaitRule{}, 0, .249, 0, 0, 0, 0},
		{"allow only", one, allow, 0, .249, 0, 0, 0, .05},
		{"ecology only", one, fishBaitRule{}, 0, .25, 0, 0, 0, .05},
		{"companion only", one, fishBaitRule{}, 0, 0, 0, 1, 0, .05},
		{"local only", one, fishBaitRule{}, 0, 0, 0, 0, 1, .05},
		{"separate tickets", pair, allow, 0, 0, .25, 0, 0, .05},
		{"second companion", pair, allow, 0, 0, .25, 2, 0, 1},
		{"second local", pair, allow, 0, 0, .25, 0, 2, 1},
		{"bottom veto", one, bottom, 12, .25, 0, 1, 1, 0},
		{"non-bottom", one, bottom, 1, .25, 0, 0, 0, 1},
		{"deny after single", pair, deny, 0, 0, .25, 2, 0, 0},
		{"deny before double", []ruleBait{corn, worm}, deny, 0, .25, 0, 0, 0, 0},
		{"double before deny", pair, deny, 0, .25, 0, 0, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			companion := make([]map[string]int64, len(tc.baits))
			local := make([]map[string]bool, len(tc.baits))
			if tc.companion > 0 {
				companion[tc.companion-1] = map[string]int64{"k": 1}
			}
			if tc.local > 0 {
				local[tc.local-1] = map[string]bool{"k": true}
			}
			diet := map[string]float64{"worm": tc.worm, "plant": tc.plant}
			got := s.biteGateDietScore("k", diet, tc.baits, tc.r, companion, local, fishRollContext{rigType: tc.rig}, cfg)
			checkBaitScoreBits(t, got, tc.want)
		})
	}
}

func TestFilterFishBaitSetWeightParity(t *testing.T) {
	s, _ := seedBaitRuleTest(t)
	enableTailGrading(t, s)
	const key = "c.roach"
	now := time.Unix(worldDayEpochUnix+23*1200, 0) // 第 23 期，轮换第 0 组
	c := fishRollContext{distributionSeconds: 1200}
	rot := baitRotation{groups: [][]string{{"拟饵"}, {"蚯蚓"}}, rotateSec: 600, mode: "soft"}
	r := fishBaitRule{allow: []string{"拟饵", "蚯蚓"}, deny: []string{"补充饵"}}
	for _, tc := range []struct {
		name        string
		ids         []string
		rule        fishBaitRule
		rot         baitRotation
		share, want float64
	}{
		{"lure x0.25", []string{"rule_lure"}, r, baitRotation{}, 2, .6343975},
		{"rotation and preferred", []string{"rule_worm", "rule_lure"}, r, rot, 2, 1.9983521249999998},
		{"skip denied bait", []string{"rule_other", "rule_worm"}, r, rot, 2, 1.4840174999999998},
		{"floor without allow", []string{"rule_lure"}, fishBaitRule{}, baitRotation{}, .1, 1.388625},
		{"floor with category allow", []string{"rule_lure"}, r, baitRotation{}, .1, .6343975},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.baitOvCache = map[string]baitOverrideEntry{"常见拟鲤": {rule: tc.rule, rot: tc.rot}}
			s.baitOvAt = time.Now()
			setRf4TailCache(s, key, 1000, map[string]float64{"rule_lure": tc.share})
			s.rf4LureShare = map[string]float64{key: 3}
			s.rf4LureTypeShare = map[string]map[int64]float64{key: {4: 3}}
			keys, weights := s.filterFishBaitSet("rules-test", tc.ids, []string{key}, []float64{2.3}, now, c)
			if !slices.Equal(keys, []string{key}) || len(weights) != 1 {
				t.Fatalf("keys = %v, weights = %v", keys, weights)
			}
			checkBaitScoreBits(t, weights[0], tc.want)
		})
	}
}

func TestGroundbaitRuleVoteSnapshot(t *testing.T) {
	s, _ := seedBaitRuleTest(t)
	// 两份内置表的鱼名回退后重叠，串行替换严格表以构造单表命中。
	original := fishBaitRulesStrict
	t.Cleanup(func() { fishBaitRulesStrict = original })
	fishBaitRulesStrict = map[string]fishBaitRule{"strict": {allow: []string{"蚯蚓"}}}
	if _, ok := lookupStrictFishBaitRule("泥鳅"); ok {
		t.Fatal("strict lookup fell back to builtin")
	}
	s.baitOvCache = map[string]baitOverrideEntry{"覆盖": {rule: fishBaitRule{allow: []string{"蚯蚓"}}}}
	s.baitOvAt = time.Now()
	cache := newFishingRollCache()
	cache.fishNamesLoaded, cache.fishNamesOK = true, true
	cache.fishNames.global = map[string]string{
		"short": "泥鳅", "long": "泥鳅鱼", "strict-only": "\ufeff S(TR)ICT ",
		"override": "覆盖", "raw": " 覆盖 ", "missing": "未收录",
	}
	loach := map[string]bool{"worm": true, "plant": true}
	// P1-5b 待修：strict 或覆盖单独命中只保留 known，原始缓存名也不会再次清洗。
	for key, want := range map[string]map[string]bool{
		"short": loach, "long": loach, "strict-only": {}, "override": {}, "raw": nil, "missing": nil,
	} {
		got, known := s.groundbaitRuleVote(t.Context(), fishRollContext{cache: cache}, key)
		if known != (want != nil) || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %#v, %t, want %#v", key, got, known, want)
		}
	}
}

func TestLookupFishRuleInOrder(t *testing.T) {
	table := map[string]fishBaitRule{
		"a":   {condition: "trim"},
		"a鱼":  {condition: "exact"},
		"a鱼鱼": {condition: "append"},
	}
	for _, tc := range []struct{ remove, want string }{{"", "exact"}, {"a鱼", "trim"}, {"a", "append"}} {
		delete(table, tc.remove)
		r, ok := lookupFishRuleIn(table, "\ufeff（A） 鱼")
		if !ok || r.condition != tc.want {
			t.Fatalf("lookup = %q, %t, want %q", r.condition, ok, tc.want)
		}
	}
}

func TestBaitScoreFormulaParity(t *testing.T) {
	for _, v := range []float64{0, .0001, .125, .2066, .5809, .9999, 1} {
		checkBaitScoreBits(t, baitVariationScore(v), 1.0+0.5*v)
	}
	for _, n := range []int{0, 1, 2, 3, 4, 5, 20} {
		checkBaitScoreBits(t, baitPreferredMultiplier(n), 1+math.Min(.15, .05*float64(n-1)))
	}
}
