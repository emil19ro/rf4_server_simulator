package gameserver

import "testing"

// #1031：同一尾镜鲤能完成博洛尼亚/赛竿的 10kg 任务，但不能推进路亚任务。
func TestQualificationRigClassBolognese(t *testing.T) {
	s, db := newRigTestServer(t)
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	sess := newProbeSess(s)
	if _, err := db.EnsureProfile(t.Context(), sess.Userid); err != nil {
		t.Fatal(err)
	}
	rod, err := s.CreateItem(t.Context(), sess.Userid, "bolo_10021_LB400", "backpack", 1)
	if err != nil {
		t.Fatal(err)
	}
	st := s.stateFor(sess.Userid)
	st.mu.Lock()
	st.GearGuid, st.RigType = rod.GUID, 1
	st.mu.Unlock()
	fish := &RolledFish{
		GearGUID: rod.GUID, FishGUID: newFishGUID(), Species: "m_carp", WeightG: 10231,
		LengthM: .81, Grade: 2, QualBait: qualificationBait{ID: "cricket", Cat: 27},
	}
	for _, call := range []int64{1, 2} {
		progress := wlSettle(t, s, sess, fish, call).Fields[3].Val
		if progress == nil || progress.Fields[2].Val == nil {
			t.Fatalf("第 %d 次 14/4 未下发资格计数器", call)
		}
		seen := make(map[uint32]bool)
		for _, counter := range progress.Fields[2].Val.Items {
			seen[counter.Fields[0].U32()] = true
		}
		if !seen[5302] || seen[1001] || seen[1002] {
			t.Errorf("第 %d 次 14/4 资格增量错误: %v", call, seen)
		}
	}
	states, err := db.QualificationStates(t.Context(), sess.Userid)
	if err != nil {
		t.Fatal(err)
	}
	if states[5302].CompletedTS == 0 || len(states[5302].Counted) != 1 {
		t.Fatal("博洛尼亚竿 10.231kg 应完成 5302")
	}
	for _, id := range []int64{1001, 1002} {
		if _, ok := states[id]; ok {
			t.Errorf("浮钓不应写入 %d", id)
		}
	}
}

func TestQualificationRigClassSpinning(t *testing.T) {
	for _, tc := range []struct {
		rod, rig int64
		want     bool
	}{
		{1, 5, true}, {2, 6, true}, {12, 22, true},
		{4, 2, false}, {3, 1, false}, {10, 12, false},
		{15, 50, false}, {16, 55, false}, {1, 0, false}, {1, 999, false},
	} {
		changed := landOnce(t, qualificationEvent{
			Species: "a_char", Grade: 3, WeightG: 3000, RodType: tc.rod, RigType: tc.rig,
		})
		for _, id := range []int64{1001, 1002, 1303} {
			if got := len(changed[id].Counted) == 1; got != tc.want {
				t.Errorf("rod=%d rig=%d rule=%d counted=%v want=%v", tc.rod, tc.rig, id, got, tc.want)
			}
		}
	}
}

// 保持同一任务的其他条件不变，先用错误钓组，再用正确钓组。
func TestQualificationRigClassEvents(t *testing.T) {
	_, db := qualTestServer(t)
	tx, err := db.SQL.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, tc := range []struct {
		id, lure     int64
		water        string
		wrong, right int64
	}{
		// 未知钓组不算浮钓，海钓拟饵和海钓沉底都不计入淡水任务。
		{9003, 0, evLocKomarino, 0, 1},
		{10201, 0, evLocKomarino, 50, 5},
		{10003, 0, evLocKomarino, 55, 12},
		// 以下五项原先只检查拟饵族，漏检路亚大类。
		{11303, 4, evLocVolkhov, 1, 5},
		{12601, 2, evLocLadogaIs, 1, 5},
		{13503, 1, evLocKuori, 1, 5},
		{14501, 2, evLocSevDon, 1, 5},
		{15202, 2, evLocKuori, 1, 5},
	} {
		active := map[int64]bool{tc.id / 1000: true}
		for _, rig := range []int64{tc.wrong, tc.right} {
			ev := qualificationEvent{
				Kind: qevFishLanded, Species: "carp", WeightG: 3000, LocLevel: tc.water,
				CatchGUID: newFishGUID(), RigType: rig,
			}
			if tc.lure != 0 {
				ev.RodType, ev.BaitCat, ev.LureType = 1, 17, tc.lure
			}
			changed, err := evaluateQualificationsTx(t.Context(), tx, 1000001, ev, 1700000000, active)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := len(changed[tc.id].Counted) == 1, rig == tc.right; got != want {
				t.Errorf("rule=%d rig=%d counted=%v want=%v", tc.id, rig, got, want)
			}
		}
	}
}

func TestQualificationRigClassMatchesPanel(t *testing.T) {
	for _, r := range qualificationRules {
		field := qualificationRule(uint64(r.ID)).Field(4)
		if got, want := qualificationRigClassFor(r.ID), int64(field.U32()); got != want {
			t.Fatalf("rule=%d rig class=%d, 5007.Idx4=%d", r.ID, got, want)
		}
	}
}
