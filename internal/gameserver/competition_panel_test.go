package gameserver

import (
	"testing"

	"rf4server/internal/proto"
	"rf4server/internal/wiregen"
)

func TestCompetitionPaidPanelRoundTrip(t *testing.T) {
	t.Parallel()
	const owner, guest = 1000001, 1000002
	db := connectTestDB(t)
	srv := newLocationTestServer(t, db)
	for _, uid := range []int64{owner, guest} {
		seedTravelTestPlayer(t, db, uid, 10000)
	}
	host := newMailTestSession(t, srv, 1, owner)
	peer := newMailTestSession(t, srv, 2, guest)
	host.sess.Token = "cup-host"
	peer.sess.Token = "cup-guest"
	request := func(h *mailTestSession, sub uint8, call uint32, args ...*proto.Value) *proto.Value {
		t.Helper()
		body, err := proto.EncodeValue(proto.Args524(args...), srv.Table())
		if err != nil {
			t.Fatal(err)
		}
		srv.handleEnvelopePayload(h.sess, proto.BuildRequestEnvelope(call, 6, sub, append(body, 0)))
		e := nextPush(t, h.envelopes)
		got, n, err := proto.DecodeValue(e.Body, 0, srv.Table())
		if e.Marker != -2 || e.CallID != call || err != nil || n != len(e.Body) {
			t.Fatalf("6/%d 应答顺序或形状错误: marker=%d call=%d err=%v", sub, e.Marker, e.CallID, err)
		}
		return got
	}
	balance := func(h *mailTestSession, silver, quota uint64) {
		t.Helper()
		p := singleListItem(t, nextMailTestPush(t, h, 2, 1), "524")
		if p.Class != "ghfbofgdflm" || p.Fields[7].U64() != silver || p.Fields[19].U64() != quota {
			t.Fatalf("档案应同步余额 %d 和剩余额度 %d，实得 %d/%d", silver, quota, p.Fields[7].U64(), p.Fields[19].U64())
		}
	}
	settings := func(fee uint64, cond uint32) *proto.Value {
		return wiregen.MustMakeObj("idmlhhjaepi", map[int]*proto.Value{
			2: proto.StrVal("鲈鱼赛"), 5: proto.U32(1), 6: proto.U32(1), 7: proto.U32(4), 8: proto.StrVal("level_a"),
			10: proto.U64(fee), 13: proto.U32(1), 14: proto.U32(80), 16: proto.U32(3), 18: proto.U32(12),
			20: proto.U32(10), 21: proto.U32(cond), 22: proto.Args(proto.S("1"), proto.StrVal("perch")),
			24: proto.U64(999999), 26: proto.StrVal("CN"), 30: proto.U32(4),
		})
	}
	room := request(host, 4, 1, settings(700, 2))
	if room.Class != "idmlhhjaepi" {
		t.Fatalf("建赛失败: %+v", room)
	}
	id := room.Fields[0].StrOr()
	if len(id) != 36 || room.Fields[6].Byte() != 1 || room.Fields[24].U64() != 595 || proto.F32FromBits(room.Fields[25].U32()) != 0.15 {
		t.Fatalf("场次 ID、时长或奖池不正确: %+v", room)
	}
	nextMailTestPush(t, host, 6, 16)
	balance(host, 9300, 4300)
	request(host, 4, 1, settings(700, 2))
	assertNoMailTestPush(t, host)
	edited := request(host, 5, 2, settings(800, 8))
	if edited.Class != "idmlhhjaepi" || edited.Fields[0].StrOr() != id || edited.Fields[21].Byte() != 8 || edited.Fields[24].U64() != 680 ||
		edited.Fields[16].Byte() != 3 || edited.Fields[18].Byte() != 12 || edited.Fields[20].Byte() != 10 || edited.Fields[30].Byte() != 4 ||
		singleListItem(t, edited.Fields[22].Val, "1").StrOr() != "perch" {
		t.Fatalf("应用设置未保留筛选条件: %+v", edited)
	}
	nextMailTestPush(t, host, 6, 16)
	balance(host, 9200, 4200)
	joined := request(peer, 7, 3, proto.StrVal(id), proto.U32(0))
	if joined.Class != "idmlhhjaepi" || joined.Fields[24].U64() != 1360 {
		t.Fatal("双人奖池错误")
	}
	nextMailTestPush(t, host, 6, 16)
	nextMailTestPush(t, peer, 6, 16)
	balance(peer, 9200, 4200)
	request(peer, 9, 4, proto.U32(2))
	for _, h := range []*mailTestSession{host, peer} {
		c := singleListItem(t, nextMailTestPush(t, h, 6, 16), "524")
		if c.Fields[23].Val.Items[1].Fields[1].Byte() != 2 {
			t.Fatal("无场次 ID 换队未同步")
		}
	}
	request(peer, 10, 5, proto.Bool(true))
	for _, h := range []*mailTestSession{host, peer} {
		c := singleListItem(t, nextMailTestPush(t, h, 6, 16), "524")
		if c.Fields[3].Byte() != 5 {
			t.Fatal("全员准备未转待开始")
		}
	}
	msg, err := proto.EncodeValue(proto.Args524(proto.StrVal("比赛消息")), srv.Table())
	if err != nil {
		t.Fatal(err)
	}
	srv.handleEnvelopePayload(peer.sess, proto.BuildRequestEnvelope(6, 6, 11, append(msg, 1)))
	for _, h := range []*mailTestSession{host, peer} {
		m := singleListItem(t, nextMailTestPush(t, h, 6, 15), "524")
		if m.Fields[1].StrOr() != "比赛消息" || m.Fields[2].U32() != guest {
			t.Fatal("比赛聊天内容或发送者错误")
		}
	}
	request(host, 8, 7)
	for _, h := range []*mailTestSession{host, peer} {
		nextMailTestPush(t, h, 6, 16)
		nextMailTestPush(t, h, 6, 17)
		balance(h, 10000, 5000)
	}
	request(host, 8, 7)
	assertNoMailTestPush(t, peer)
	assertNoMailTestPush(t, host)
}

func TestCompetitionRejectsInvalidSettings(t *testing.T) {
	t.Parallel()
	env := newDLineTestEnv(t, 1000001)
	for _, fields := range []map[int]*proto.Value{
		{10: proto.U64(^uint64(0))},
		{10: proto.U64(700), 11: proto.U32(1), 26: proto.StrVal("GL")},
		{13: proto.U32(20), 14: proto.U32(10)},
		{22: proto.Args(proto.S("1"), proto.U32(1))},
	} {
		got := env.invoke(t, 6, 4, proto.Args524(wiregen.MustMakeObj("idmlhhjaepi", fields)))
		if got.Kind != proto.KindNull {
			t.Fatalf("非法设置被接受: %+v", fields)
		}
	}
	if env.invoke(t, 6, 1, nil).ArgCount() != 0 {
		t.Fatal("非法设置产生了比赛")
	}
}
