package gameserver

import "testing"

func TestMultiHookExtraFishUsesUserHuntState(t *testing.T) {
	s, _ := newStaticRigTestServer(t)
	const uid = int64(1000001)
	rod, _, groups := selectedHookMarineRig(t, s, []string{"corn", "fish_pieces"})
	setBaitRuleSwitch(t, s, "1")
	setBaitRuleTunable(t, s, "bait_exact_only", "1")
	setBaitRuleTunable(t, s, "bait_first_roll_enabled", "1")
	setBaitRuleTunable(t, s, "fish_hunt_enabled", "1")
	setBaitRuleTunable(t, s, "grade_ratio_enabled", "0")
	st := &FishState{GearGuid: rod, RigType: 59, Loc: evLocOstrog, Bait: "corn", Bonus: neutralFishingSkillBonus(),
		BaitFirstSpecies: "burbot"}
	now := weatherTimeAt(12)
	f, c := s.rollBiteFishLocked(uid, st, false, func(bool) fishRollContext {
		return fishRollContext{rigType: st.RigType, now: now, hasPos: true, x: 100, z: 100,
			biteRoll: func() float64 { return 0 }}
	})
	if f == nil || f.Species != "burbot" || f.HookGUID != groups[1].hookGUID || !f.HuntStageKnown || f.HuntLoc != st.Loc {
		t.Fatalf("主鱼应按鱼块钩命中并带鱼猎落点：%+v", f)
	}
	f.GearGUID = rod
	f.QualBait = s.qualificationMountedBait(t.Context(), f)
	f.WeightG = 200
	more := s.rollExtraFishForRig(t.Context(), uid, rod, st.Loc, st.Bait, st.Bonus, c, f,
		multiHookConfig{Enabled: true, MaxTotal: 2, BiteProb: 1, BudgetK: 1, SizeDecay: 1})
	if len(more) != 1 || more[0].HookGUID != groups[0].hookGUID {
		t.Fatalf("额外鱼应独立命中玉米钩，实际 %+v", more)
	}
	if !more[0].HuntStageKnown || more[0].HuntLoc != f.HuntLoc || more[0].HuntSpot != f.HuntSpot {
		t.Errorf("副钩鱼应有与主钩相同的鱼猎落点：主钩 %s/%d，副钩 %s/%d",
			f.HuntLoc, f.HuntSpot, more[0].HuntLoc, more[0].HuntSpot)
	}
	if h := s.loadFishHuntState(t.Context(), uid, f.HuntLoc, f.HuntSpot); h.ValidBites != 2 {
		t.Errorf("主副钩应分别记有效咬口，共得到 %d", h.ValidBites)
	}
}
