package gameserver

import (
	"testing"

	"rf4server/internal/proto"
)

func callSkillCommand(t *testing.T, srv *Server, sess *Session, sub uint8, args *proto.Value) uint64 {
	t.Helper()
	body, ok := (&handlerBox{srv: srv, sess: sess, main: 5, sub: sub, tree: args}).invoke(t)
	if !ok {
		t.Fatalf("5/%d 未被处理", sub)
	}
	return treeAvailPoints(t, decodeTreeValue(t, srv, body))
}

func TestSkillGroupAndLinkShareLevels(t *testing.T) {
	srv := sharedSkillTestServer(t, 10)
	ctx := t.Context()
	sess := &Session{ID: 1, Userid: sharedSkillUID, Srv: srv}
	if err := srv.DB.AddSkillPoints(ctx, sharedSkillUID, 2, 100); err != nil {
		t.Fatal(err)
	}
	if err := srv.DB.AddSkillPoints(ctx, sharedSkillUID, 11, 100); err != nil {
		t.Fatal(err)
	}

	if got := callSkillCommand(t, srv, sess, 2, proto.Args524(proto.U32(2), proto.U32(718))); got != 8 {
		t.Fatalf("first learn available=%d", got)
	}
	if got := callSkillCommand(t, srv, sess, 2, proto.Args524(proto.U32(2), proto.U32(721))); got != 7 {
		t.Fatalf("same-group learn available=%d", got)
	}
	if got := callSkillCommand(t, srv, sess, 2, proto.Args524(proto.U32(11), proto.U32(1008))); got != 6 {
		t.Fatalf("cross-category learn available=%d", got)
	}
	for _, node := range []int64{718, 721, 1008, 1020} {
		if rank := sharedSkillRank(t, srv, node); rank != 3 {
			t.Fatalf("node %d rank=%d", node, rank)
		}
	}
	if spent := srv.skillSpentPoints(ctx, sharedSkillUID); spent != 3 {
		t.Fatalf("spent=%d", spent)
	}
	tree, err := srv.BuildSkillTree311(ctx, sharedSkillUID, ^uint64(0))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		cat  int64
		node int64
	}{{2, 718}, {2, 721}, {11, 1008}, {11, 1020}} {
		cat := sharedSkillCategoryForTest(t, tree, item.cat)
		if level := u32Of(sharedSkillNodeForTest(t, cat, item.node).Field(3).Num); level != 3 {
			t.Fatalf("tree cat=%d node=%d level=%d", item.cat, item.node, level)
		}
	}
}

type sharedSkillPage struct {
	cat      int64
	points   float64
	unlocked map[int64]uint32
}

func checkSharedSkillPages(t *testing.T, pages ...sharedSkillPage) {
	t.Helper()
	s := sharedSkillTestServer(t, 10)
	ctx := t.Context()
	for _, page := range pages {
		if page.points > 0 {
			if err := s.DB.AddSkillPoints(ctx, sharedSkillUID, page.cat, page.points); err != nil {
				t.Fatal(err)
			}
		}
	}
	sess := &Session{ID: 1, Userid: sharedSkillUID, Srv: s}
	body, ok := (&handlerBox{srv: s, sess: sess, main: 5, sub: 1, tree: proto.Args524()}).invoke(t)
	if !ok {
		t.Fatal("5/1 未处理")
	}
	tree := decodeTreeValue(t, s, body)
	for _, page := range pages {
		for source, cat := range map[string]*proto.Value{
			"5/1": skillCategoryForTest(t, tree, page.cat),
			"312": s.buildSingleSkill312(ctx, sharedSkillUID, page.cat),
		} {
			if got := proto.F32FromBits(cat.Fields[1].U32()); got != float32(page.points) {
				t.Errorf("%s cat=%d mastery=%g want %g", source, page.cat, got, page.points)
			}
			for node, want := range page.unlocked {
				if got := u32Of(skillNodeForTest(t, cat, node).Field(6).Num); got != want {
					t.Errorf("%s node=%d unlocked=%d want %d", source, node, got, want)
				}
			}
		}
	}
}

func TestConventionalReelUnlockBothPages(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		spin, sea    float64
		light, heavy uint32
	}{
		{"issue 1030", 100, 30, 1, 1},
		{"sea only", 0, 100, 1, 1},
		{"below light", 49.9, 49.9, 0, 0},
		{"light", 50, 0, 1, 0},
		{"below heavy", 30, 89.9, 1, 0},
		{"heavy", 0, 90, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSharedSkillPages(t,
				sharedSkillPage{2, tc.spin, map[int64]uint32{718: tc.light, 721: tc.heavy}},
				sharedSkillPage{11, tc.sea, map[int64]uint32{1008: tc.light, 1020: tc.heavy}},
			)
		})
	}
}

func TestConventionalReelLearnAcrossPages(t *testing.T) {
	t.Parallel()
	s := sharedSkillTestServer(t, 10)
	ctx := t.Context()
	sess := &Session{ID: 1, Userid: sharedSkillUID, Srv: s}
	if err := s.DB.AddSkillPoints(ctx, sharedSkillUID, 2, 50); err != nil {
		t.Fatal(err)
	}
	learn := func(cat, node uint32, want uint64) {
		t.Helper()
		if got := callSkillCommand(t, s, sess, 2, proto.Args524(proto.U32(cat), proto.U32(node))); got != want {
			t.Fatalf("node=%d available=%d want %d", node, got, want)
		}
	}
	learn(11, 1008, 8)
	learn(11, 1020, 8) // 已有共享等级，重型仍锁定。
	if err := s.DB.AddSkillPoints(ctx, sharedSkillUID, 11, 90); err != nil {
		t.Fatal(err)
	}
	learn(2, 721, 7)
	learn(2, 715, 7) // 抽停竿仍要求纺车自身达到 90%。
	for _, node := range []int64{718, 721, 1008, 1020} {
		if got := sharedSkillRank(t, s, node); got != 2 {
			t.Errorf("node=%d rank=%d want 2", node, got)
		}
	}
}

func TestConventionalReelRefreshOnCatch(t *testing.T) {
	t.Parallel()
	t.Run("spin to sea", func(t *testing.T) {
		checkSharedSkillRefreshOnCatch(t, 5, 2, 50, 11, 1008)
	})
	t.Run("sea to spin", func(t *testing.T) {
		checkSharedSkillRefreshOnCatch(t, 50, 11, 90, 2, 721)
	})
}

func TestConventionalReelUsesEachCategoryGearBonus(t *testing.T) {
	t.Parallel()
	s := sharedSkillTestServer(t, 10)
	effects := effectiveFishingEffects{
		Mastery:     map[int64]float64{2: 45, 11: 30},
		GearMastery: map[int64]float64{11: 5},
	}
	light := skillNodeDef{CatID: 11, NodeID: 1008, UnlockPct: 50}
	if effects.unlocked(light) {
		t.Fatal("海钓加成不能叠到纺车熟练度上")
	}
	effects.GearMastery[2] = 5
	if !effects.unlocked(light) {
		t.Fatal("纺车有效熟练度达到 50% 后，海钓轻型轮仍锁定")
	}
	effects.Mastery[11] = 45
	if s.sharedSkillUnlockedByGain(11, effects, 0.2) {
		t.Fatal("轻型轮已由纺车解锁，海钓再达标不应重复推送")
	}
}

func TestSkillResetByCategoryAndNode(t *testing.T) {
	srv := sharedSkillTestServer(t, 10)
	sess := &Session{ID: 1, Userid: sharedSkillUID, Srv: srv}

	if got := callSkillCommand(t, srv, sess, 2, proto.Args524(proto.U32(1), proto.U32(514))); got != 8 {
		t.Fatalf("learn available=%d", got)
	}
	for _, node := range []int64{514, 701, 313, 1002} {
		if rank := sharedSkillRank(t, srv, node); rank != 1 {
			t.Fatalf("linked node %d rank=%d", node, rank)
		}
	}
	if got := callSkillCommand(t, srv, sess, 3, proto.Args524(proto.U32(1), proto.U32(514))); got != 9 {
		t.Fatalf("node reset available=%d", got)
	}
	for _, node := range []int64{514, 701, 313, 1002} {
		if rank := sharedSkillRank(t, srv, node); rank != 0 {
			t.Fatalf("node reset left %d=%d", node, rank)
		}
	}

	if got := callSkillCommand(t, srv, sess, 2, proto.Args524(proto.U32(1), proto.U32(514))); got != 8 {
		t.Fatalf("second learn available=%d", got)
	}
	if got := callSkillCommand(t, srv, sess, 3, proto.Args524(proto.U32(1))); got != 9 {
		t.Fatalf("category reset available=%d", got)
	}
	for _, node := range []int64{514, 701, 313, 1002} {
		if rank := sharedSkillRank(t, srv, node); rank != 0 {
			t.Fatalf("category reset left %d=%d", node, rank)
		}
	}
}
