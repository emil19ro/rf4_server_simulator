package gameserver

import (
	"testing"

	"rf4server/internal/logging"
	"rf4server/internal/proto"
)

func TestHanditemSkillUnlockBothPages(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		float, bottom float64
		sling, cobra  uint32
	}{
		{"float only", 100, 0, 1, 1},
		{"bottom only", 17.6, 100, 1, 1},
		{"below both", 44.9, 44.9, 0, 0},
		{"sling", 45, 0, 1, 0},
		{"below cobra", 45, 84.9, 1, 0},
		{"cobra", 0, 85, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSharedSkillPages(t,
				sharedSkillPage{1, tc.float, map[int64]uint32{530: tc.sling, 531: tc.cobra}},
				sharedSkillPage{3, tc.bottom, map[int64]uint32{330: tc.sling, 331: tc.cobra}},
			)
		})
	}
}

func TestHanditemSkillLearnAndResetAcrossPages(t *testing.T) {
	t.Parallel()
	s := sharedSkillTestServer(t, 10)
	ctx := t.Context()
	sess := &Session{ID: 1, Userid: sharedSkillUID, Srv: s}
	if err := s.DB.AddSkillPoints(ctx, sharedSkillUID, 1, 45); err != nil {
		t.Fatal(err)
	}
	check := func(sub uint8, cat, node uint32, points uint64, sling, cobra int64) {
		t.Helper()
		args := proto.Args524(proto.U32(cat))
		if node != 0 {
			args = proto.Args524(proto.U32(cat), proto.U32(node))
		}
		body, ok := (&handlerBox{srv: s, sess: sess, main: 5, sub: sub, tree: args}).invoke(t)
		if !ok {
			t.Fatalf("5/%d 未处理", sub)
		}
		tree := decodeTreeValue(t, s, body)
		if got := treeAvailPoints(t, tree); got != points {
			t.Fatalf("5/%d cat=%d node=%d available=%d want %d", sub, cat, node, got, points)
		}
		for _, item := range []struct{ cat, node, rank int64 }{{1, 530, sling}, {3, 330, sling}, {1, 531, cobra}, {3, 331, cobra}} {
			page := skillCategoryForTest(t, tree, item.cat)
			if got := u32Of(skillNodeForTest(t, page, item.node).Field(3).Num); int64(got) != item.rank {
				t.Fatalf("node=%d rank=%d want %d", item.node, got, item.rank)
			}
		}
	}
	check(2, 3, 307, 9, 0, 0) // 其他水底技能仍按自己的熟练度解锁。
	check(2, 3, 331, 9, 0, 0)
	check(2, 3, 330, 8, 1, 0)
	check(2, 1, 530, 7, 2, 0)
	check(2, 3, 330, 6, 3, 0)
	check(2, 1, 530, 6, 3, 0)
	if err := s.DB.AddSkillPoints(ctx, sharedSkillUID, 3, 85); err != nil {
		t.Fatal(err)
	}
	check(2, 1, 531, 5, 3, 1)
	check(3, 1, 530, 8, 0, 1)
	check(3, 3, 330, 8, 0, 1)
	check(3, 3, 0, 9, 0, 0)
}

func TestHanditemSkillGearStaysWithItsCategory(t *testing.T) {
	t.Parallel()
	s := sharedSkillTestServer(t, 10)
	ctx := t.Context()
	rod, err := s.CreateItem(ctx, sharedSkillUID, "bolo_10073_BL600", "backpack", 1) // 浮子 +10%
	if err != nil {
		t.Fatal(err)
	}
	st := s.stateFor(sharedSkillUID)
	st.mu.Lock()
	st.GearGuid = rod.GUID
	st.mu.Unlock()
	if err := s.DB.AddSkillPoints(ctx, sharedSkillUID, 3, 40); err != nil {
		t.Fatal(err)
	}
	if ok, reason := s.skillLearn(ctx, sharedSkillUID, 3, 330); ok || reason != "locked" {
		t.Fatalf("浮子加成错误叠加到水底: %v %s", ok, reason)
	}
	if err := s.DB.AddSkillPoints(ctx, sharedSkillUID, 1, 35); err != nil {
		t.Fatal(err)
	}
	if ok, reason := s.skillLearn(ctx, sharedSkillUID, 3, 330); !ok {
		t.Fatalf("浮子 35+10 应能在水底页加点: %s", reason)
	}
	st.mu.Lock()
	st.GearGuid = ""
	st.mu.Unlock()
	node := skillNodeForTest(t, s.buildSingleSkill312(ctx, sharedSkillUID, 3), 330)
	if u32Of(node.Field(6).Num) != 0 || u32Of(node.Field(3).Num) != 1 {
		t.Fatal("放竿后应重新锁定且保留已投入的一级")
	}
}

func TestHanditemSkillRefreshOnCatch(t *testing.T) {
	t.Parallel()
	checkSharedSkillRefreshOnCatch(t, 1, 1, 45, 3, 330)
}

func checkSharedSkillRefreshOnCatch(t *testing.T, rig, cat int64, threshold float64, otherCat, otherNode int64) {
	t.Helper()
	s := sharedSkillTestServer(t, 10)
	sess, received := progressNotificationSession(t, s, 1862)
	if err := s.DB.AddSkillPoints(t.Context(), sharedSkillUID, cat, threshold-0.4); err != nil {
		t.Fatal(err)
	}
	s.randFloat = func() float64 { return 0 } // 每尾 +0.2%
	st := s.stateFor(sharedSkillUID)
	// 第一尾未达标，第二尾刚好达标，重放第二尾不再推送。
	for i, want := range []int{0, 1, 0} {
		if i < 2 {
			fish := &RolledFish{FishGUID: newFishGUID(), Species: "perch", Grade: 2, WeightG: 642, LengthM: .28}
			st.mu.Lock()
			st.Pending, st.Hooked, st.RigType = fish, true, rig
			st.mu.Unlock()
		}
		c := &Ctx{Sess: sess, Main: 14, Sub: 4, Log: logging.Discard()}
		if body, ok := s.fishingEndSettle(c); !ok || len(body) == 0 {
			t.Fatal("缺少结算响应")
		}
		for _, fn := range c.afterResponse {
			fn()
		}
		batch := progressNotificationBatch(t, sess, received)
		if got := progressNotificationCount(batch, 4); got != want {
			t.Fatalf("第 %d 次结算推送技能树 %d 次，期望 %d", i+1, got, want)
		}
		for _, env := range batch {
			if env.Main == 2 && env.Sub == 4 {
				tree := decodeTreeValue(t, s, env.Body).ArgItem(0)
				other := skillCategoryForTest(t, tree, otherCat)
				if u32Of(skillNodeForTest(t, other, otherNode).Field(6).Num) != 1 {
					t.Fatalf("钓法 %d 达到 %g%% 时钓法 %d 的节点 %d 未解锁", cat, threshold, otherCat, otherNode)
				}
			}
		}
	}
	if got, err := s.DB.GetSkillPoints(t.Context(), sharedSkillUID, cat); err != nil || got != threshold {
		t.Fatalf("重放后钓法 %d 熟练度 %g，期望 %g，err=%v", cat, got, threshold, err)
	}
}

func TestHanditemSkillLinkPreservesCategoryEffects(t *testing.T) {
	t.Parallel()
	s := sharedSkillTestServer(t, 10)
	// 升级后再启动，水底节点的效果不能覆盖浮子页已有的独立配置。
	if _, err := s.DB.SQL.Exec(`UPDATE skill_fish_effect_def SET source='custom',per_level=0.02
		WHERE cat_id=1 AND node_id IN (530,531)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ensureFishSkillEffects(t.Context()); err != nil {
		t.Fatal(err)
	}
	var kept int
	if err := s.DB.SQL.QueryRow(`SELECT COUNT(*) FROM skill_fish_effect_def WHERE cat_id=1
		AND node_id IN (530,531) AND source='custom' AND per_level=0.02`).Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("浮子页保留的工具效果=%d want 2 err=%v", kept, err)
	}
}
