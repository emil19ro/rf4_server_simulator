package gameserver

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"

	"rf4server/internal/config"
	"rf4server/internal/logging"
	"rf4server/internal/proto"
	"rf4server/internal/store"
	"rf4server/internal/wiregen"
)

type dlineTestEnv struct {
	srv  *Server
	db   *store.DB
	sess *Session
}

func newDLineTestEnv(t *testing.T, uid int64) *dlineTestEnv {
	t.Helper()
	db := openMigratedTestDB(t)
	srv := NewServer(config.Game{Tunnel: config.Tunnel{PSK: "dline"}}, logging.Discard(), nil)
	srv.SetDB(db)
	sess := &Session{ID: 1, Userid: uid, Srv: srv, log: logging.Discard()}
	return &dlineTestEnv{srv: srv, db: db, sess: sess}
}

func (e *dlineTestEnv) ctx(main, sub uint8, tree *proto.Value) *Ctx {
	return &Ctx{
		Sess: e.sess, Main: int(main), Sub: int(sub), Tree: tree,
		DecodeOK: tree != nil, ExpectResponse: true, Log: logging.Discard(),
	}
}

func (e *dlineTestEnv) invoke(t *testing.T, main, sub uint8, tree *proto.Value) *proto.Value {
	t.Helper()
	h := e.srv.dispatch.lookup(main, sub)
	if h == nil {
		t.Fatalf("handler %d/%d not registered", main, sub)
	}
	body, handled := h(e.ctx(main, sub, tree))
	if !handled {
		t.Fatalf("handler %d/%d not handled", main, sub)
	}
	v, n, err := proto.DecodeValue(body, 0, wiregen.Table())
	if err != nil {
		t.Fatalf("decode %d/%d: %v", main, sub, err)
	}
	if n != len(body) {
		t.Fatalf("decode %d/%d consumed=%d len=%d", main, sub, n, len(body))
	}
	return v
}

func decodeWrappedBytes(t *testing.T, v *proto.Value) *proto.Value {
	t.Helper()
	if v.Kind != proto.KindBytes {
		t.Fatalf("expected bytes, got %s", v.Kind)
	}
	raw, err := hex.DecodeString(v.Hex)
	if err != nil {
		t.Fatal(err)
	}
	inner, _, err := proto.DecodeValue(raw, 0, wiregen.Table())
	if err != nil {
		t.Fatalf("decode wrapped object: %v", err)
	}
	return inner
}

// singleListItem 断言响应是 args(code) 的单元素列表，并返回该元素。
func singleListItem(t *testing.T, v *proto.Value, code string) *proto.Value {
	t.Helper()
	if v.Kind != proto.KindArgs || v.Code == nil || *v.Code != code {
		t.Fatalf("expected args(%q), got kind=%s code=%v", code, v.Kind, v.Code)
	}
	if len(v.Items) != 1 {
		t.Fatalf("expected single item, got %d", len(v.Items))
	}
	return v.Items[0]
}

func TestAchievementsAndFishTrophiesAreDynamic(t *testing.T) {
	t.Parallel()
	env := newDLineTestEnv(t, 42)
	registerAchievementHandlers(env.srv.dispatch)
	ctx := context.Background()

	if err := env.db.UnlockAchievement(ctx, 42, 110, 0.75, 100); err != nil {
		t.Fatal(err)
	}
	v := env.invoke(t, 3, 3, nil)
	if v.Kind != proto.KindArgs || v.Code == nil || *v.Code != "114" || len(v.Items) != 130 {
		t.Fatalf("unexpected 3/3 shape: kind=%s code=%v len=%d", v.Kind, v.Code, len(v.Items))
	}
	var achieved *proto.Value
	for _, item := range v.Items {
		if item.Fields[0].Num != nil && *item.Fields[0].Num == 110 {
			achieved = item
			break
		}
	}
	if achieved == nil || achieved.Fields[1].Num == nil || *achieved.Fields[1].Num != 1 {
		t.Fatalf("achievement 110 state missing: %+v", achieved)
	}
	if achieved.Fields[2].Num == nil || proto.F32FromBits(uint32(*achieved.Fields[2].Num)) != 0.75 {
		t.Fatalf("progress=%v", achieved.Fields[2].Num)
	}
	if achieved.Fields[4].Num == nil || *achieved.Fields[4].Num != unixToFiletime100ns(100) {
		t.Fatalf("filetime=%v", achieved.Fields[4].Num)
	}

	for _, row := range []struct {
		fish     string
		weight   int64
		grade    int64
		locLevel string
	}{
		// 3/17 是「渔夫稀有鱼」陈列面板，只收上星（3）及以上；下面这条 grade 1 的
		// c.roach 必须被过滤掉，所以该鱼种在面板里只剩下 grade 3 的那尾。
		{"c.roach", 100, 1, "level_a"},
		{"c.roach", 300, 3, "level_a"},
		{"perch", 900, 3, "level_a"},
		{"pike", 500, 3, "level_b"},
	} {
		if err := env.db.CatchLogInsert(ctx, 42, "loc", row.weight, row.fish, row.fish, row.weight,
			0.3, "keep", "worm", row.grade, 10, 20, row.locLevel); err != nil {
			t.Fatal(err)
		}
	}
	v = env.invoke(t, 3, 17, nil)
	if v.Kind != proto.KindArgs || v.Code == nil || *v.Code != "132" || len(v.Items) != 2 {
		t.Fatalf("unexpected 3/17 shape: %+v", v)
	}
	if v.Items[0].Fields[0].Str == nil || *v.Items[0].Fields[0].Str != "level_a" {
		t.Fatalf("first trophy group=%+v", v.Items[0].Fields[0])
	}
	if v.Items[0].Fields[1].Val.Code == nil || *v.Items[0].Fields[1].Val.Code != "129" {
		t.Fatalf("fish card list container code=%v, want 129", v.Items[0].Fields[1].Val.Code)
	}
	cards := v.Items[0].Fields[1].Val.Items
	if len(cards) != 2 {
		t.Fatalf("level_a should contain one best card per fish: %+v", cards)
	}
	if cards[0].Fields[0].Str == nil || *cards[0].Fields[0].Str != "c.roach" || *cards[0].Fields[2].Num != 300 {
		t.Fatalf("c.roach best card=%+v", cards[0])
	}
	if cards[1].Fields[0].Str == nil || *cards[1].Fields[0].Str != "perch" || *cards[1].Fields[2].Num != 900 {
		t.Fatalf("perch card=%+v", cards[1])
	}
	if v.Items[1].Fields[0].Str == nil || *v.Items[1].Fields[0].Str != "level_b" {
		t.Fatalf("second trophy group=%+v", v.Items[1].Fields[0])
	}
}

func TestSocialHandlerRegistrations(t *testing.T) {
	d := NewDispatch(nil)
	registerHandlers(d)

	for _, tc := range []struct {
		sub  uint8
		want Handler
	}{
		{1, hSocialMove},
		{2, hSocialCurrent},
		{3, hSocialCurrent},
		{4, hSocialMembers},
		{10, hSocialPublic},
		{12, hU32ArrEmpty},
		{18, hSocialUserProfile},
		{19, hSocialUserCard},
		{20, hSocialMostExp},
		{21, hSocialAbsoluteRecords},
		{22, hSocialRecordFish},
		{24, hSocialNamedFish},
	} {
		got := d.lookup(24, tc.sub)
		if got == nil || reflect.ValueOf(got).Pointer() != reflect.ValueOf(tc.want).Pointer() {
			t.Errorf("24/%d handler = %p, want %p", tc.sub, got, tc.want)
		}
	}
}

func TestSocialHandlersUseRequestedUIDAndWater(t *testing.T) {
	t.Parallel()
	env := newDLineTestEnv(t, 100)
	registerSocialHandlers(env.srv.dispatch)
	ctx := context.Background()

	if _, err := env.db.EnsureProfile(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.EnsureProfile(ctx, 200); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.SQL.ExecContext(ctx, `UPDATE profile SET name='target-player', level=37, region='CN' WHERE uid=200`); err != nil {
		t.Fatal(err)
	}

	v := env.invoke(t, 24, 18, proto.Args524(proto.U32(200)))
	card := decodeWrappedBytes(t, v)
	if card.Class != "feaidppnpch" ||
		card.Fields[0].Num == nil || *card.Fields[0].Num != 200 {
		t.Fatalf("24/18 card=%+v", card)
	}
	v = env.invoke(t, 24, 19, proto.Args524(proto.U32(200)))
	card = decodeWrappedBytes(t, v)
	if card.Class != "dgbmlekfpbg" || *card.Fields[0].Num != 200 ||
		card.Fields[1].Str == nil || *card.Fields[1].Str != "target-player" || *card.Fields[4].Num != 37 {
		t.Fatalf("24/19 card=%+v", card)
	}
	// 24/19.f5 与 307.f16 同字段：按稀有鱼种去重，而不是按稀有渔获条数。
	if err := env.db.CatchLogInsert(ctx, 200, "level_a", 1, "rare_a", "稀有 A", 900, 0.3, "keep", "worm", 3, 10, 20, "level_a"); err != nil {
		t.Fatal(err)
	}
	if err := env.db.CatchLogInsert(ctx, 200, "level_a", 1, "rare_a", "稀有 A", 950, 0.31, "keep", "worm", 3, 10, 20, "level_a"); err != nil {
		t.Fatal(err)
	}
	if err := env.db.CatchLogInsert(ctx, 200, "level_a", 1, "rare_b", "稀有 B", 1200, 0.35, "release", "worm", 4, 10, 20, "level_a"); err != nil {
		t.Fatal(err)
	}
	v = env.invoke(t, 24, 19, proto.Args524(proto.U32(200)))
	card = decodeWrappedBytes(t, v)
	if got := u32Of(card.Fields[5].Num); got != 2 {
		t.Fatalf("24/19.f5 should count 2 rare species, got %d", got)
	}

	if err := env.db.CatchLogInsert(ctx, 100, "level_a", 1, "c.roach", "蟑螂", 400, 0.2, "keep", "worm", 1, 5, 10, "level_a"); err != nil {
		t.Fatal(err)
	}
	if err := env.db.CatchLogInsert(ctx, 100, "level_a", 2, "c.roach", "蟑螂", 800, 0.4, "keep", "worm", 2, 8, 20, "level_a"); err != nil {
		t.Fatal(err)
	}
	v = env.invoke(t, 24, 22, proto.Args524(proto.StrVal("level_a")))
	if v.Kind != proto.KindObj || v.Class != "kijhfkcpngc" || *v.Fields[1].Num != 800 {
		t.Fatalf("24/22 best=%+v", v)
	}
	v = env.invoke(t, 24, 22, proto.Args524(proto.StrVal("missing")))
	if v.Kind != proto.KindNull {
		t.Fatalf("24/22 missing should be null, got %s", v.Kind)
	}

	v = env.invoke(t, 24, 21, proto.Args524(proto.StrVal("absolute"), proto.U32(7), proto.StrVal("FULL"), proto.StrVal("zh-CN")))
	var board map[string]any
	if err := json.Unmarshal(mustHex(t, v.Hex), &board); err != nil {
		t.Fatal(err)
	}
	if board["id"] != "absolute" || board["type"] != "FULL" || board["locale"] != "zh-CN" {
		t.Fatalf("24/21 board=%v", board)
	}
	v = env.invoke(t, 24, 24, proto.Args524(proto.StrVal("level_x")))
	var named map[string]any
	if err := json.Unmarshal(mustHex(t, v.Hex), &named); err != nil {
		t.Fatal(err)
	}
	if named["placeid"] != "level_x" {
		t.Fatalf("24/24 named=%v", named)
	}
}

func mustHex(t *testing.T, h string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(h)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCompetitionLeaveWithoutID(t *testing.T) {
	t.Parallel()
	env := newDLineTestEnv(t, 1000001)
	h := newReceiptTestSession(t, env.srv, 1, "competition-leave")
	request := func(sub uint8, callID uint32, args ...*proto.Value) *proto.Value {
		t.Helper()
		body, err := proto.EncodeValue(proto.Args524(args...), env.srv.Table())
		if err != nil {
			t.Fatal(err)
		}
		h.send(6, sub, callID, body, 0)
		resp := waitReceiptResponse(t, h)
		v, n, err := proto.DecodeValue(resp.Body, 0, env.srv.Table())
		if err != nil || n != len(resp.Body) || resp.Marker != -2 || resp.CallID != callID {
			t.Fatalf("6/%d 响应异常: marker=%d call=%d err=%v", sub, resp.Marker, resp.CallID, err)
		}
		return v
	}
	create := func(callID uint32) string {
		t.Helper()
		v := request(4, callID, proto.StrVal("Cup"), proto.StrVal("level_a"), proto.U32(4), proto.U32(2))
		if v.Class != "idmlhhjaepi" || v.Fields[0].Str == nil || u32Of(v.Fields[3].Num) != uint32(store.CompetitionRegistration) {
			t.Fatalf("6/4 未创建等待中的比赛: %+v", v)
		}
		return *v.Fields[0].Str
	}

	first := create(1)
	if v := request(2, 2); v.Class != "idmlhhjaepi" || v.Fields[0].StrOr() != first {
		t.Fatalf("退出前未加载到当前比赛: %+v", v)
	}
	if v := request(8, 3); v.Kind != proto.KindNull {
		t.Fatalf("6/8 应答应为 null，实得 %s", v.Kind)
	}
	if v := request(2, 4); v.Kind != proto.KindNull {
		t.Fatalf("退出后 6/2 仍加载到比赛: %s", v.Class)
	}
	if v := request(1, 5); v.ArgCodeStr() != "3" || v.ArgCount() != 0 {
		t.Fatalf("最后一人退出后比赛列表应为空: %+v", v)
	}

	second := create(6)
	request(8, 3)                      // 重放上一场的退出请求
	request(8, 7, proto.StrVal(first)) // 显式指定已失效的 ID
	request(8, 8, proto.U32(42))       // 未识别的参数
	if v := request(2, 9); v.Class != "idmlhhjaepi" || v.Fields[0].StrOr() != second {
		t.Fatalf("旧请求或未知参数误退了新比赛: %+v", v)
	}
}

func TestCompetitionLeaveWithoutIDRespectsMembersAndState(t *testing.T) {
	t.Parallel()
	env := newDLineTestEnv(t, 1)
	id := env.invoke(t, 6, 13, nil).Fields[0].StrOr()
	target := proto.Args524(proto.StrVal(id))
	env.sess.Userid = 2
	env.invoke(t, 6, 7, target)

	env.sess.Userid = 1
	env.invoke(t, 6, 8, nil)
	c, err := env.db.GetCompetition(t.Context(), id)
	if err != nil || c.Owner != 2 || len(c.Members) != 1 || c.Members[0].UID != 2 {
		t.Fatalf("创建者退出后应保留其余成员并转移队长: %+v err=%v", c, err)
	}
	env.sess.Userid = 2
	env.invoke(t, 6, 12, target)
	env.invoke(t, 6, 8, proto.Args524())
	c, err = env.db.CompetitionForUser(t.Context(), 2)
	if err != nil || c == nil || c.ID != id || c.State != store.CompetitionRunning {
		t.Fatalf("无参退出不应移除进行中的比赛: %+v err=%v", c, err)
	}
}

func TestCompetitionHandlerLifecycleAndResults(t *testing.T) {
	t.Parallel()
	env := newDLineTestEnv(t, 1)
	registerCompetitionHandlers(env.srv.dispatch)
	ctx := context.Background()

	v := env.invoke(t, 6, 4, proto.Args524(
		proto.StrVal("Cup"), proto.StrVal("level_a"), proto.U32(4), proto.U32(2),
	))
	if v.Class != "idmlhhjaepi" || v.Fields[0].Str == nil || v.Fields[3].Num == nil || *v.Fields[3].Num != uint64(store.CompetitionRegistration) {
		t.Fatalf("6/4 create=%+v", v)
	}
	compID := *v.Fields[0].Str
	list := env.invoke(t, 6, 1, nil)
	if list.Code == nil || *list.Code != "3" || len(list.Items) != 1 || *list.Items[0].Fields[0].Str != compID {
		t.Fatalf("6/1 list=%+v", list)
	}
	loaded := env.invoke(t, 6, 2, nil)
	if loaded.Class != "idmlhhjaepi" || *loaded.Fields[0].Str != compID {
		t.Fatalf("6/2 load=%+v", loaded)
	}
	env.sess.Userid = 2
	env.invoke(t, 6, 7, proto.Args524(proto.StrVal(compID)))
	env.invoke(t, 6, 7, proto.Args524(proto.StrVal(compID)))
	c, err := env.db.GetCompetition(ctx, compID)
	if err != nil || len(c.Members) != 2 {
		t.Fatalf("idempotent join members=%d err=%v", len(c.Members), err)
	}
	env.invoke(t, 6, 10, proto.Args524(proto.StrVal(compID)))
	env.invoke(t, 6, 10, proto.Args524(proto.StrVal(compID)))
	env.invoke(t, 6, 12, proto.Args524(proto.StrVal(compID)))
	c, _ = env.db.GetCompetition(ctx, compID)
	if c.State != store.CompetitionRegistration {
		t.Fatalf("non-owner changed state to %d", c.State)
	}

	env.sess.Userid = 1
	env.invoke(t, 6, 12, proto.Args524(proto.StrVal(compID)))
	c, _ = env.db.GetCompetition(ctx, compID)
	if c.State != store.CompetitionRunning {
		t.Fatalf("owner start state=%d", c.State)
	}
	if err := env.db.CatchLogInsert(ctx, 1, "level_a", 1, "c.roach", "蟑螂", 500, 0.2, "keep", "worm", 1, 5, 10, "level_a"); err != nil {
		t.Fatal(err)
	}
	if err := env.db.CatchLogInsert(ctx, 2, "level_a", 2, "perch", "鲈鱼", 900, 0.3, "keep", "worm", 2, 8, 20, "level_a"); err != nil {
		t.Fatal(err)
	}
	v = env.invoke(t, 6, 3, nil)
	if v.Class != "kabpkpdlcbc" || v.Fields[0].Val == nil || len(v.Fields[0].Val.Items) != 2 {
		t.Fatalf("6/3 result shape=%+v", v)
	}
	first := v.Fields[0].Val.Items[0]
	if *first.Fields[5].Num != 2 || *first.Fields[2].Num != 900 {
		t.Fatalf("6/3 ranking first=%+v", first)
	}
}
