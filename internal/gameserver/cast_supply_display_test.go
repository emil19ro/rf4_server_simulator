package gameserver

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"rf4server/internal/logging"
	"rf4server/internal/proto"
)

func TestCastSuppliesAreIndependentAcrossRodsAndRecasts(t *testing.T) {
	s, db := newRigTestServer(t)
	sess, peer := newTunnelProbe(t, s)
	first, second := baitTestRod(t, s), baitTestRod(t, s)
	_, dip := baitTestMount(t, s, first, "dip_op_s", 2, 450)
	_, pva := baitTestMount(t, s, first, "pva_stick_s", 1, 0)
	_, other := baitTestMount(t, s, second, "pva_stick_s", 1, 0)
	for _, rod := range []string{first, second} {
		st := s.selectFishingRod(sess.Userid, rod)
		st.mu.Lock()
		st.CastTs, st.CastActive, st.RigType = time.Now(), true, 12
		st.mu.Unlock()
		hFishingFall(&Ctx{Sess: sess, Main: 14, Sub: 3, Log: logging.Discard()})
	}
	// 第一根竿直接重抛，只能补上尚有库存的小药。
	st := s.fishingStateForRod(sess.Userid, first)
	if err := sess.prepareBaitForCast(st, first); err != nil {
		t.Fatal(err)
	}
	if env := awaitPushEnvelope(t, peer); env.Main != 4 || env.Sub != 21 {
		t.Fatal("未同步补挂来源")
	}
	current := rigCompsOf(awaitRodModelPush(t, peer, first, 0).Field(5).Val)
	replacement := current[catDip].GUID
	if replacement == "" || replacement == dip || current[catPVAStick].GUID != "" {
		t.Fatalf("重抛后应只补一份小药 %+v", current)
	}
	env := awaitPushEnvelope(t, peer)
	body, _, err := proto.DecodeValue(env.Body, 0, sess.Table())
	if err != nil || env.Main != 4 || env.Sub != 21 {
		t.Fatalf("重抛旧挂件未清理 %v", err)
	}
	ids := deepGUIDs(body)
	if !slices.Contains(ids, dip) || !slices.Contains(ids, pva) || slices.Contains(ids, other) {
		t.Fatalf("重抛错误清理了其他竿的挂件 %v", ids)
	}
	if row, err := db.GetItemByGUID(t.Context(), replacement); err != nil || row == nil || row.Qty != 1 {
		t.Fatalf("备用小药应留到下一次入水才消耗 %v %v", row, err)
	}
	sess.Push4_22Full()
	held := rigCompsOf(awaitRodModelPush(t, peer, second, 0).Field(5).Val)
	if held[catPVAStick].GUID != other || held[catDip].GUID != "" {
		t.Fatalf("切竿影响了第二根竿的用料 %+v", held)
	}
	// 搏鱼继续时不能提前移除，断件终止本杆后只清理一次。
	ctx := &Ctx{Sess: sess, Log: logging.Discard()}
	secondState := s.fishingStateForRod(sess.Userid, second)
	s.applyGearBreakState(ctx, secondState, &gearBreakOutcome{KeepFight: true})
	end := &gearBreakOutcome{ComponentBroken: true}
	s.applyGearBreakState(ctx, secondState, end)
	if !slices.Equal(end.retiredSupplies, []string{other}) || len(sess.takeCastSupplies(second)) != 0 {
		t.Fatalf("断件终止后显示引用未正确清理 %v", end.retiredSupplies)
	}
}

func TestCastSuppliesStayVisibleUntilRetrieve(t *testing.T) {
	for _, qty := range []int64{1, 2} {
		t.Run(fmt.Sprint(qty), func(t *testing.T) {
			s, db := newRigTestServer(t)
			sess, peer := newTunnelProbe(t, s)
			rod := baitTestRod(t, s)
			mountHookForBaitTest(t, s, rod, 0)
			_, dip := baitTestMount(t, s, rod, "dip_op_s", qty, 450)
			_, pva := baitTestMount(t, s, rod, "pva_stick_s", qty, 0)
			st := s.selectFishingRod(sess.Userid, rod)
			st.mu.Lock()
			st.CastTs, st.CastActive, st.RigType = time.Now(), true, 12
			st.mu.Unlock()
			fall := &Ctx{Sess: sess, Main: 14, Sub: 3, Log: logging.Discard()}
			for range 2 {
				hFishingFall(fall)
			}
			if err := s.consumeCastBait(sess, st); err != nil {
				t.Fatal(err)
			}
			checkQty := func() {
				t.Helper()
				for _, id := range []string{"dip_op_s", "pva_stick_s"} {
					var n int64
					if err := db.SQL.QueryRow("SELECT COALESCE(SUM(qty),0) FROM item WHERE uid=? AND item_id=?", sess.Userid, id).Scan(&n); err != nil || n != qty-1 {
						t.Fatalf("%s 剩余 %d，应只消耗一份，err=%v", id, n, err)
					}
				}
			}
			checkQty()
			// 主动推一次竿树作为分界。入水不能先删挂件，中途刷新仍须显示本杆用料。
			sess.Push4_22ItemGUIDs([]string{rod})
			water := awaitRodModelPush(t, peer, rod, 0)
			checkSlots := func(tree *proto.Value, d, p string) {
				t.Helper()
				comps := rigCompsOf(tree.Field(5).Val)
				if comps[catDip].GUID != d || comps[catPVAStick].GUID != p {
					t.Fatalf("小药和 PVA 棒显示不符，期望 %q、%q，实际 %+v", d, p, comps)
				}
			}
			checkSlots(water, dip, pva)
			sess.Push4_22FightSync(rod, nil)
			checkSlots(awaitRodModelPush(t, peer, rod, 0), dip, pva)
			if comps := s.storedRigComponents(t.Context(), rod); comps[catDip].GUID != "" || comps[catPVAStick].GUID != "" {
				t.Fatal("显示用的已消耗物品被写回了实际装配")
			}
			retrieve := &Ctx{Sess: sess, Main: 14, Sub: 4, Log: logging.Discard()}
			if body, ok := hFishingEnd(retrieve); !ok || len(body) == 0 {
				t.Fatal("收竿失败")
			}
			for _, callback := range retrieve.afterResponse {
				callback()
			}
			checkQty()
			actual := s.storedRigComponents(t.Context(), rod)
			d, p := actual[catDip].GUID, actual[catPVAStick].GUID
			if (d != "") != (qty > 1) || (p != "") != (qty > 1) || d == dip || p == pva {
				t.Fatalf("收竿后补挂不符 %+v", actual)
			}
			if qty > 1 {
				// 补挂从背包移除来源堆，先刷来源再同步新实例。
				if env := awaitPushEnvelope(t, peer); env.Main != 4 || env.Sub != 21 {
					t.Fatalf("缺少补挂库存更新 %d/%d", env.Main, env.Sub)
				}
			}
			checkSlots(awaitRodModelPush(t, peer, rod, treeCreatedVersion(t, water)), d, p)
			env := awaitPushEnvelope(t, peer)
			body, _, err := proto.DecodeValue(env.Body, 0, sess.Table())
			if err != nil || env.Main != 4 || env.Sub != 21 {
				t.Fatalf("缺少旧挂件清理 %d/%d %v", env.Main, env.Sub, err)
			}
			ids := deepGUIDs(body)
			if !slices.Contains(ids, dip) || !slices.Contains(ids, pva) {
				t.Fatalf("清理挂件不完整 %v", ids)
			}
		})
	}
}
