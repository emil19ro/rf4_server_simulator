package gameserver

import (
	"math"
	"strconv"
	"testing"
	"time"

	"rf4server/internal/logging"
	"rf4server/internal/proto"
)

// 按 4.0.25034 的 28/1 逐字段核对这 11 条 5007，包括非空的零长度数组。
func TestAnniversaryRuleWire(t *testing.T) {
	kg := proto.F32Bits
	maxKG := kg(math.MaxFloat32)
	checkQualificationWireRules(t, map[uint64]qualificationRuleWire{
		19101: {F1: 4, F3: 10, F17: []string{evLocKomarino, evLocVyunok, evLocBelaya}, F19: []string{"muckworm"}},
		19103: {F3: 1, F14: kg(1), F15: maxKG, F16: []string{"carp"}, F17: []string{evLocKomarino, evLocVyunok, evLocOstrog}},
		19202: {F1: 4, F3: 9, F5: []uint32{1, 2}, F11: []uint32{19}, F17: []string{evLocKomarino, evLocVyunok, evLocOstrog, evLocBelaya, evLocElk}},
		19301: {F3: 1, F14: kg(0.6), F15: maxKG, F16: []string{"s.bream"}, F17: []string{evLocKomarino, evLocVyunok, evLocOstrog}},
		19603: {F3: 1, F4: 3, F7: []uint32{1}, F8: []uint32{1, 2, 3}, F14: kg(5), F15: maxKG, F17: []string{evLocVolkhov, evLocSura, evLocSevDon}},
		20002: {F3: 1, F14: kg(5), F15: maxKG, F17: []string{evLocKomarino, evLocVyunok, evLocBelaya, evLocElk}},
		20101: {F3: 1, F14: kg(2), F15: maxKG, F16: []string{"s.orfe"}, F17: []string{evLocKomarino, evLocVyunok, evLocBelaya}},
		20102: {F3: 1, F14: kg(3), F15: maxKG, F16: []string{"e.chub"}, F17: []string{evLocKomarino, evLocVyunok, evLocBelaya}},
		20104: {F1: 4, F3: 8, F5: []uint32{1, 2}, F6: []uint32{1, 2, 3}, F14: kg(1.5), F15: maxKG, F17: []string{evLocKuori, evLocVolkhov, evLocSura, evLocBelaya, evLocElk}, F23: kg(3)},
		20203: {F3: 1, F12: []uint32{3, 4}, F17: []string{evLocKomarino, evLocVyunok, evLocOstrog, evLocElk}},
		20401: {F1: 4, F3: 4, F16: []string{"sig", "sig_vouksa", "sig_ludoga", "sig_valaam"}, F17: []string{evLocLadoga, evLocLadogaIs}},
	})
}

func TestAnniversaryCatchConditions(t *testing.T) {
	rules := make(map[int64]qualificationRuleDef)
	for _, r := range eventQualificationRules {
		rules[r.ID] = r
	}
	for _, tc := range []struct {
		id        int64
		ev        qualificationEvent
		bySpecies bool
	}{
		{19101, qualificationEvent{LocLevel: evLocVyunok, Species: "perch", Bait: "muckworm", BaitCat: 27}, true},
		{19103, qualificationEvent{LocLevel: evLocKomarino, Species: "carp", WeightG: 1000}, false},
		{19202, qualificationEvent{LocLevel: evLocElk, Species: "perch", RodType: 2, BaitCat: 17, LureType: 19, RigType: 35}, true},
		{19301, qualificationEvent{LocLevel: evLocOstrog, Species: "s.bream", WeightG: 600}, false},
		{19603, qualificationEvent{LocLevel: evLocSura, Species: "carp", WeightG: 5000, RigType: 12, ReelType: 1, ReelSize: 3}, false},
		{20002, qualificationEvent{LocLevel: evLocElk, Species: "carp", WeightG: 5000}, false},
		{20101, qualificationEvent{LocLevel: evLocBelaya, Species: "s.orfe", WeightG: 2000}, false},
		{20102, qualificationEvent{LocLevel: evLocVyunok, Species: "e.chub", WeightG: 3000}, false},
		{20104, qualificationEvent{LocLevel: evLocVolkhov, Species: "perch", WeightG: 1500, RodType: 1, RodPower: "ML", LineStrengthKG: 3}, true},
		{20203, qualificationEvent{LocLevel: evLocOstrog, Species: "perch", Grade: 3}, false},
		{20401, qualificationEvent{LocLevel: evLocLadogaIs, Species: "sig_ludoga"}, true},
	} {
		t.Run(strconv.FormatInt(tc.id, 10), func(t *testing.T) {
			count := rules[tc.id].Counted
			ev := tc.ev
			ev.CatchGUID = "fish"
			want := ev.CatchGUID
			if tc.bySpecies {
				want = ev.Species
			}
			if got := count(ev); got != want {
				t.Fatalf("合规渔获去重键=%q，期望 %q", got, want)
			}
			reject := func(change func(*qualificationEvent)) {
				t.Helper()
				bad := ev
				change(&bad)
				if count(bad) != "" {
					t.Fatalf("不应计入 %+v", bad)
				}
			}
			reject(func(e *qualificationEvent) { e.LocLevel = evLocNorthSea })
			if ev.WeightG > 0 {
				reject(func(e *qualificationEvent) { e.WeightG-- })
			}
			switch tc.id {
			case 19101:
				reject(func(e *qualificationEvent) { e.Bait = "worm" })
				reject(func(e *qualificationEvent) { e.BaitCat = 17 })
			case 19103, 19301, 20101, 20102, 20401:
				reject(func(e *qualificationEvent) { e.Species = "sig_p" })
			case 19202:
				reject(func(e *qualificationEvent) { e.LureType = 10 })
				reject(func(e *qualificationEvent) { e.BaitCat = 27 })
				reject(func(e *qualificationEvent) { e.RodType = 0 })
			case 19603:
				reject(func(e *qualificationEvent) { e.ReelType = 2 })
				reject(func(e *qualificationEvent) { e.ReelSize = 0 })
				reject(func(e *qualificationEvent) { e.ReelSize = 4 })
				reject(func(e *qualificationEvent) { e.RigType = 1 })
			case 20104:
				reject(func(e *qualificationEvent) { e.LineStrengthKG = 0 })
				reject(func(e *qualificationEvent) { e.LineStrengthKG = 3.01 })
				reject(func(e *qualificationEvent) { e.RodPower = "M" })
				reject(func(e *qualificationEvent) { e.RodType = 0 })
				reject(func(e *qualificationEvent) { e.RodType = 3 })
			case 20203:
				reject(func(e *qualificationEvent) { e.Grade = 2; e.Rarity = 2 })
				reject(func(e *qualificationEvent) { e.Grade = 5 })
			}
		})
	}
}

func TestAnniversaryReelFromOriginalRod(t *testing.T) {
	s, db := newRigTestServer(t)
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	sess := newProbeSess(s)
	rod, err := s.CreateItem(t.Context(), sess.Userid, "feeder_10126_FD390", "backpack", 1)
	if err != nil {
		t.Fatal(err)
	}
	fish := &RolledFish{FishGUID: newFishGUID(), GearGUID: rod.GUID, Species: "carp", WeightG: 5000, LocLevel: evLocSevDon}
	count := anniversaryRule(19603).Counted
	if count(s.qualificationEventForCatch(t.Context(), fish, 12)) != "" {
		t.Fatal("未装轮不应计数")
	}
	for _, tc := range []struct {
		reel string
		size int64
		want bool
	}{{"spin_5018", 3, true}, {"spin_5020", 4, false}} {
		reel, err := s.CreateItem(t.Context(), sess.Userid, tc.reel, "backpack", 1)
		if err != nil {
			t.Fatal(err)
		}
		runRodSet(t, s, sess, rod.GUID, reel.GUID, 0)
		if _, err := db.SQL.Exec("DELETE FROM rig_component WHERE rig_guid=? AND slot=6", rod.GUID); err != nil {
			t.Fatal(err)
		}
		ev := s.qualificationEventForCatch(t.Context(), fish, 12)
		if ev.ReelType != 1 || ev.ReelSize != tc.size || (count(ev) != "") != tc.want {
			t.Fatalf("%s 装配后轮型/尺寸/钓组=%d/%d/%d，计数键=%q", tc.reel, ev.ReelType, ev.ReelSize, ev.RigType, count(ev))
		}
	}
}

func TestAnniversaryAlternativesGrantOnce(t *testing.T) {
	for _, tc := range []struct {
		id             int64
		species, other string
	}{{20101, "s.orfe", "e.chub"}, {20102, "e.chub", "s.orfe"}} {
		t.Run(tc.species, func(t *testing.T) {
			s, db := newStaticRigTestServer(t)
			defer db.Close()
			ctx := &Ctx{Sess: newProbeSess(s), Log: logging.Discard()}
			uid := ctx.Sess.Userid
			setEventStageGifts(t, s, db, `{"20":{"2":[{"item":"bcr_5008","qty":1}]}}`)
			if plans := s.eventStageGiftPlans(); len(plans) != 1 {
				t.Fatalf("阶段奖励配置未生效 %v", plans)
			}
			setMultiHookTunableForTest(t, s, eventEndKey, float64(time.Now().Unix()+3600))
			setMultiHookTunableForTest(t, s, eventNewYearKey, 0)
			setMultiHookTunableForTest(t, s, eventAnniversaryKey, 1)
			ids := qualificationBranchRuleIDs(20, func(id int64) bool { return id == 20101 || id == 20102 })
			completeQualificationTasks(t, db, uid, ids)
			if len(s.ensureEventStageGifts(t.Context(), uid)) != 0 || len(s.ensureQualificationCups(t.Context(), uid)) != 0 {
				t.Fatal("两条路径均未完成时不能发奖")
			}
			ev := qualificationEvent{Kind: qevFishLanded, CatchGUID: newFishGUID(), LocLevel: evLocBelaya, Species: tc.species, WeightG: 3000}
			changed := s.evaluateQualifications(ctx, ev)
			if changed[tc.id].CompletedTS <= 0 {
				t.Fatalf("未记录达标路径 %d", tc.id)
			}
			if items := s.ensureEventStageGifts(t.Context(), uid); len(items) != 1 || items[0].ItemID != "bcr_5008" {
				t.Fatalf("阶段奖错误 %v", items)
			}
			if cups := s.ensureQualificationCups(t.Context(), uid); len(cups) != 1 || cups[0].ItemID != "reward_bday26_prem" {
				t.Fatalf("奖杯错误 %v", cups)
			}
			s.evaluateQualifications(ctx, ev)
			ev.Species, ev.CatchGUID = tc.other, newFishGUID()
			s.evaluateQualifications(ctx, ev)
			states, err := db.QualificationStates(t.Context(), uid)
			if err != nil {
				t.Fatal(err)
			}
			if len(states[tc.id].Counted) != 1 || len(states[20101].Counted)+len(states[20102].Counted) != 1 {
				t.Fatal("重放或另一条路径不应再写进度")
			}
			// 重连快照也只能出现实际完成的路径。
			paths := 0
			for _, counter := range s.build5003(t.Context(), uid).Fields[2].Val.Items {
				id := int64(*counter.Fields[0].Num)
				if id == 20101 || id == 20102 {
					paths++
					if id != tc.id || *counter.Fields[2].Num == 0 {
						t.Fatalf("快照中的完成路径不符 %d", id)
					}
				}
			}
			if paths != 1 {
				t.Fatalf("快照中的完成路径数=%d", paths)
			}
			if len(s.ensureEventStageGifts(t.Context(), uid)) != 0 || len(s.ensureQualificationCups(t.Context(), uid)) != 0 {
				t.Fatal("重复发奖")
			}
		})
	}
}

// 同一鱼种在两个允许水域只计一次，关闭、过期或未选择的分支不补进度。
func TestAnniversaryWhitefishDistinctSpecies(t *testing.T) {
	s := eventTestServerBranches(t, true, false, "20")
	if err := s.DB.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := &Ctx{Sess: newProbeSess(s), Log: logging.Discard()}
	now := time.Now().Unix()
	catch := func(species, loc string, want int) {
		t.Helper()
		ev := qualificationEvent{Kind: qevFishLanded, CatchGUID: newFishGUID(), Species: species, LocLevel: loc}
		s.evaluateQualifications(ctx, ev)
		states, err := s.DB.QualificationStates(t.Context(), ctx.Sess.Userid)
		if err != nil {
			t.Fatal(err)
		}
		st := states[20401]
		if len(st.Counted) != want || (st.CompletedTS > 0) != (want == 4) {
			t.Fatalf("%s %s 进度 %d/4，完成时间 %g", loc, species, len(st.Counted), st.CompletedTS)
		}
	}
	setMultiHookTunableForTest(t, s, eventEndKey, float64(now-1))
	catch("sig", evLocLadoga, 0)
	setMultiHookTunableForTest(t, s, eventEndKey, float64(now+3600))
	setMultiHookTunableForTest(t, s, eventAnniversaryKey, 0)
	catch("sig", evLocLadoga, 0)
	setMultiHookTunableForTest(t, s, eventAnniversaryKey, 1)
	s.tunMu.Lock()
	s.tunText[eventBranchesKey] = "19"
	s.tunMu.Unlock()
	catch("sig", evLocLadoga, 0)
	s.tunMu.Lock()
	s.tunText[eventBranchesKey] = "20"
	s.tunMu.Unlock()
	catch("sig", evLocLadoga, 1)
	catch("sig", evLocLadogaIs, 1)
	catch("sig_p", evLocLadoga, 1)
	catch("sig_vouksa", evLocLadogaIs, 2)
	catch("sig_ludoga", evLocLadoga, 3)
	catch("sig_valaam", evLocLadogaIs, 4)
	catch("sig", evLocLadoga, 4)
}
