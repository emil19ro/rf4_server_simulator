package gameserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"rf4server/internal/logging"
	"rf4server/internal/proto"
	"rf4server/internal/store"
)

func starDecision(t *testing.T, s *Server, uid int64, f *RolledFish, keep bool, name string, extra ...*RolledFish) {
	t.Helper()
	sess := newProbeSess(s)
	sess.Userid = uid
	st := s.stateFor(uid)
	st.mu.Lock()
	st.Pending, st.Hooked, st.CastActive, st.Resolved = f, true, false, false
	st.Loc, st.Bait, st.Batch = "loc900_01", "wrong_bait", extra
	st.mu.Unlock()
	args := []*proto.Value{proto.Guid(strings.Repeat("0", 32)), proto.Guid(f.FishGUID)}
	sub := 6
	if keep {
		sub = 5
	} else {
		args = append(args, proto.StrVal(name))
	}
	req := &Ctx{Sess: sess, Main: 14, Sub: sub, Tree: proto.Args524(args...), DecodeOK: true, ExpectResponse: true, Log: logging.Discard()}
	handler := s.fishingRelease
	if keep {
		handler = s.fishingKeep
	}
	if body, ok := handler(req); !ok || len(body) == 0 || st.Pending != nil {
		t.Fatalf("14/%d 未完成，pending=%+v", sub, st.Pending)
	}
}

func TestStarResidentLifecycle(t *testing.T) {
	s, db := seedBaitRuleTest(t)
	ctx := t.Context()
	const uid = 1000001
	const other = 1000002
	const place = "level_900_rules"
	if _, err := db.SQL.Exec(`DELETE FROM loc_wiki_fish WHERE loc='rules-test' AND fish_key='frog'`); err != nil {
		t.Fatal(err)
	}
	setBaitRuleSwitch(t, s, "1")
	setBaitRuleTunable(t, s, "star_resident_recatch_chance", "1")
	first := &RolledFish{FishGUID: strings.Repeat("a", 32), Species: "c.roach", Grade: 4, WeightG: 10000, LengthM: 1, BaitItem: "worm", LocLevel: place}
	settle := func(player int64, f *RolledFish, ts float64) {
		t.Helper()
		if _, err := s.settleCatchOnce(ctx, player, f, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SQL.Exec("UPDATE catch_log SET ts=? WHERE uid=? AND catch_guid=?", ts, player, f.FishGUID); err != nil {
			t.Fatal(err)
		}
	}
	settle(uid, first, 100.75)
	starDecision(t, s, uid, first, false, "Old Soldier")
	id := first.FishGUID
	check := func(w, count int64, state int) {
		t.Helper()
		r, err := db.StarResidentGet(ctx, id)
		if err != nil || r.Name != "Old Soldier" || r.UID != uid || r.Catches != count || r.WeightG != w || r.State != state || r.Place != place {
			t.Fatalf("居民=%+v err=%v", r, err)
		}
	}
	check(10000, 1, 1)
	roll := func(weight int64) *RolledFish {
		t.Helper()
		f := s.rollFishForHook("loc900_02", 0, neutralFishingSkillBonus(), fishRollContext{baits: []string{"rule_worm"}})
		if f == nil || f.NamedID != id || !f.StarRecatch || f.FishGUID == id || f.Name != "Old Soldier" || f.WeightG != weight || f.Grade != 4 || !f.LuckProtected || f.BaitItem != "rule_worm" {
			t.Fatalf("重钓鱼=%+v", f)
		}
		f.LocLevel = place
		return f
	}
	if f := s.rollFish(place, "missing"); f != nil {
		t.Fatalf("未命中鱼口也派了居民 %+v", f)
	}
	setBaitRuleTunable(t, s, "star_resident_recatch_chance", "0")
	if f := s.rollFish(place, "rule_worm"); f == nil || f.StarRecatch {
		t.Fatalf("关闭重钓=%+v", f)
	}
	setBaitRuleTunable(t, s, "star_resident_recatch_chance", "1")
	for _, tc := range []struct {
		cap  float64
		used map[string]bool
	}{
		{1, nil}, {0, map[string]bool{id: true}},
	} {
		f := s.rollFishWithRules(place, "rule_worm", tc.cap, neutralFishingSkillBonus(), fishRollContext{hookedResidents: tc.used})
		if f == nil || f.StarRecatch {
			t.Fatalf("同杆重复或超重派鱼=%+v", f)
		}
	}
	second := roll(10000)
	settle(uid, second, 110.2)
	starDecision(t, s, uid, second, false, "Renamed")
	starDecision(t, s, uid, second, false, "Renamed")
	check(11200, 2, 1)
	third := roll(11200)
	if third.LengthM != 1.0385 {
		t.Fatalf("增长后长度=%v", third.LengthM)
	}
	settle(other, third, 120)
	starDecision(t, s, other, third, false, "")
	check(12544, 3, 1)
	history, err := db.StarResidentHistoryList(ctx, id)
	if err != nil || len(history) != 3 || history[0].UID != uid || history[0].CaughtAt != 100 || history[0].Bait != "worm" || history[1].WeightG != 10000 || history[1].Bait != "rule_worm" || history[2].UID != other || history[2].WeightG != 11200 {
		t.Fatalf("历史=%+v err=%v", history, err)
	}
	var n int
	if err := db.SQL.QueryRow("SELECT COUNT(*) FROM catch_log WHERE uid=? AND weight_g=10000 AND length_m=1", uid).Scan(&n); err != nil || n != 2 {
		t.Fatalf("原始钓获日志数=%d err=%v", n, err)
	}
	fourth := roll(12544)
	settle(other, fourth, 130)
	starDecision(t, s, other, fourth, true, "")
	check(12544, 3, 0)
	history, err = db.StarResidentHistoryList(ctx, id)
	if err != nil || len(history) != 4 || history[3].WeightG != 12544 || history[3].CaughtAt != 130 {
		t.Fatalf("入护历史=%+v err=%v", history, err)
	}
	if list, err := db.StarResidentList(ctx, place); err != nil || len(list) != 0 {
		t.Fatalf("入护后榜单=%v err=%v", list, err)
	}
	if f := s.rollFish(place, "rule_worm"); f == nil || f.StarRecatch {
		t.Fatalf("已入护又重钓=%+v", f)
	}
}

func TestStarResidentBoard(t *testing.T) {
	env := newDLineTestEnv(t, 90)
	registerSocialHandlers(env.srv.dispatch)
	const place = "level_016_yama"
	board := func() []any {
		t.Helper()
		before := time.Now().Unix()
		v := env.invoke(t, 24, 24, proto.Args524(proto.StrVal(place)))
		var p map[string]any
		if err := json.Unmarshal(mustHex(t, v.Hex), &p); err != nil {
			t.Fatal(err)
		}
		items, ok := p["namedfish"].([]any)
		if v.Kind != proto.KindBytes || !ok || len(p) != 4 || p["placeid"] != place || p["success"] != true || p["modified"].(float64) < float64(before) {
			t.Fatalf("24/24=%v", p)
		}
		return items
	}
	if items := board(); len(items) != 0 {
		t.Fatalf("空榜=%+v", items)
	}
	r := &store.StarResident{FishID: "1234567890abcdef1234567890abcdef", Species: "perch", Name: "Old Soldier", Place: "loc16_31", WeightG: 3235, LengthM: .655, Grade: 4}
	c := &store.StarResidentCatch{UID: 6493092, CatchGUID: r.FishID, CaughtAt: 1794425623, WeightG: 3235, LengthM: .655, Bait: "spinnerbaits_2238"}
	if err := env.db.StarResidentInsert(t.Context(), r, c); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.SQL.Exec(`INSERT INTO star_resident_catch(fish_id,catch_guid,uid,caught_ts,weight_g,length_m,bait) VALUES(?,'another',92,1794425624,3400,.66,'fly')`, r.FishID); err != nil {
		t.Fatal(err)
	}
	items := board()
	if len(items) != 1 {
		t.Fatalf("榜单=%+v", items)
	}
	fish := items[0].(map[string]any)
	history := fish["history"].([]any)
	if len(fish) != 4 || fish["id"] != "12345678-90ab-cdef-1234-567890abcdef" || fish["name"] != "Old Soldier" || fish["systemID"] != "perch" || len(history) != 2 {
		t.Fatalf("卡片=%+v", fish)
	}
	h := history[0].(map[string]any)
	if len(h) != 5 || h["id"] != float64(6493092) || h["catched"] != float64(1794425623) || h["weight"] != 3.235 || h["length"] != .655 || h["baitID"] != "spinnerbaits_2238" || history[1].(map[string]any)["id"] != float64(92) {
		t.Fatalf("历史=%+v", history)
	}
}

func TestStarResidentBatchAndRecovery(t *testing.T) {
	s, db := newRigTestServer(t)
	ctx := t.Context()
	const uid = recoveryUID
	if _, err := db.EnsureProfile(ctx, uid); err != nil {
		t.Fatal(err)
	}
	newResident := func(id string) *RolledFish {
		t.Helper()
		r := &store.StarResident{FishID: id, Species: "perch", Name: "Old Fish", WeightG: 5000, LengthM: .7, Grade: 4}
		if err := db.StarResidentInsert(ctx, r, nil); err != nil {
			t.Fatal(err)
		}
		return &RolledFish{FishGUID: newFishGUID(), NamedID: id, Name: r.Name, Species: r.Species, WeightG: r.WeightG, LengthM: r.LengthM, Grade: r.Grade, StarRecatch: true, BaitItem: "fly", XP: 10}
	}
	ordinary := func() *RolledFish {
		return &RolledFish{FishGUID: newFishGUID(), Species: "perch", WeightG: 300, LengthM: .2, Grade: 1, XP: 10}
	}
	extra := newResident("extra")
	setBaitRuleTunable(t, s, "star_resident_growth_per_catch", "0.20")
	starDecision(t, s, uid, ordinary(), false, "", extra)
	if r, err := db.StarResidentGet(ctx, "extra"); err != nil || r.WeightG != 6000 || r.State != 1 {
		t.Fatalf("额外鱼放生=%+v err=%v", r, err)
	}
	extra.FishGUID, extra.WeightG = newFishGUID(), 6000
	starDecision(t, s, uid, ordinary(), true, "", extra)
	if r, err := db.StarResidentGet(ctx, "extra"); err != nil || r.State != 0 {
		t.Fatalf("额外鱼入护=%+v err=%v", r, err)
	}

	fish := newResident("saved")
	if _, err := s.settleCatchOnce(ctx, uid, fish, 1); err != nil {
		t.Fatal(err)
	}
	st := s.stateFor(uid)
	st.mu.Lock()
	st.Pending, st.CastActive, st.Hooked, st.Resolved = fish, false, true, false
	st.mu.Unlock()
	saved, err := db.LoadFishingState(ctx, uid)
	if err != nil || saved.Pending == nil || !saved.Pending.StarRecatch || saved.Pending.NamedID != "saved" {
		t.Fatalf("重钓快照=%+v err=%v", saved, err)
	}
	restored := s.newFishState(uid, saved)
	restored.persist.recoverCompleted = true
	entry, err := s.recoverCompletedCatchLocked(restored)
	if err != nil || entry == nil || entry.EchoGUID != fish.FishGUID || entry.NameZh != "Old Fish" {
		t.Fatalf("恢复入护=%+v err=%v", entry, err)
	}
	if r, err := db.StarResidentGet(ctx, "saved"); err != nil || r.State != 0 {
		t.Fatalf("恢复入护后居民=%+v err=%v", r, err)
	}
}
