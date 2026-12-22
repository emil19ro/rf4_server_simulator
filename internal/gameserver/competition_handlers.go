package gameserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"rf4server/internal/proto"
	"rf4server/internal/store"
	"rf4server/internal/wiregen"
)

const defaultCompetitionDurationSec int64 = 3600

func registerCompetitionHandlers(d *Dispatch) {
	d.Register(6, 1, hCompetitionList)
	d.Register(6, 2, hCompetitionLoad)
	d.Register(6, 3, hCompetitionResults)
	d.Register(6, 4, hCompetitionCreate)
	d.Register(6, 5, hCompetitionChange)
	d.Register(6, 6, hCompetitionKick)
	d.Register(6, 7, hCompetitionJoin)
	d.Register(6, 8, hCompetitionLeave)
	d.Register(6, 9, hCompetitionChangeTeam)
	d.Register(6, 10, hCompetitionReady)
	d.Register(6, 11, hCompetitionMessage)
	d.Register(6, 12, hCompetitionStart)
	d.Register(6, 13, hCompetitionTestCreate)
	d.Register(6, 14, hCompetitionTestJoin)
}

func competitionDB(ctx *Ctx) *store.DB {
	if ctx == nil || ctx.Sess == nil || ctx.Sess.Srv == nil {
		return nil
	}
	return ctx.Sess.Srv.DB
}

func encodeCompetitionValue(ctx *Ctx, v *proto.Value) ([]byte, bool) {
	body, err := proto.EncodeValue(v, ctx.Sess.Table())
	if err != nil {
		ctx.Log.Error("6/x 响应编码失败", "cmd", ctx.Key(), "err", err)
		return nil, false
	}
	return body, true
}

func competitionNull(ctx *Ctx) ([]byte, bool) {
	return encodeCompetitionValue(ctx, proto.Null())
}

// 客户端在只有组织者时禁用开赛按钮。聊天指令只允许组织者开启本人的单人赛。
func hCompetitionMessage(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil || !ctx.Tree.IsKind(proto.KindArgs) || ctx.Tree.ArgCount() != 1 {
		return nil, true
	}
	text := strings.TrimSpace(ctx.Tree.ArgItem(0).StrOr())
	if text == "" {
		return nil, true
	}
	dbCtx, cancel := newDBContext()
	defer cancel()
	room, err := db.CompetitionForUser(dbCtx, ctx.Sess.Userid)
	if err != nil || room == nil || room.State == store.CompetitionFinished {
		return nil, true
	}
	if text != "单人开赛" && text != "/start" {
		if !ctx.Sess.allowPublicChat(time.Now()) {
			return nil, true
		}
		msg := buildChatEchoPush("", text, uint64(ctx.Sess.Userid), 0).ArgItem(0)
		for _, m := range room.Members {
			for _, sess := range ctx.Sess.Srv.sessionsForUID(m.UID) {
				sess.Push(6, 15, proto.Args524(msg))
			}
		}
		return nil, true
	}
	id := room.ID
	c, err := db.StartSoloCompetition(dbCtx, id, ctx.Sess.Userid)
	if err != nil {
		ctx.Log.Info("6/11 单人开赛未成功", "comp", id, "err", err)
	} else {
		notifyCompetitionUpdate(ctx, c)
	}
	return nil, true
}

func competitionMemberList(c *store.Competition) *proto.Value {
	members := c.Members
	items := make([]*proto.Value, 0, len(members))
	for _, member := range members {
		state := uint32(1)
		if member.Ready {
			state = 2
		}
		role := member.Team
		if member.UID == c.Owner && role == 0 {
			role = 1
		}
		items = append(items, wiregen.MustMakeObj("khkhngaihbk", map[int]*proto.Value{
			0: proto.U32(uint32(member.UID)),
			1: proto.U32(uint32(role)),
			2: proto.U32(state),
		}))
	}
	return proto.Args(proto.S("5"), items...)
}

func buildCompetitionObject(c *store.Competition) *proto.Value {
	started := uint64(0)
	if c.StartedTS > 0 {
		started = unixToFiletime100ns(c.StartedTS)
	}
	durationPreset := uint32(0)
	switch c.DurationSec {
	case 1800:
		durationPreset = 1
	case 3600:
		durationPreset = 2
	case 7200:
		durationPreset = 4
	}
	rules := readCompetitionRules(c)
	fish := make([]*proto.Value, 0, len(rules.FishKeys))
	for _, key := range rules.FishKeys {
		fish = append(fish, proto.StrVal(key))
	}
	var commission float32
	if rules.Currency == 0 {
		commission = 0.15
	}
	return wiregen.MustMakeObj("idmlhhjaepi", map[int]*proto.Value{
		0:  proto.StrVal(c.ID),
		1:  proto.U32(uint32(c.Owner)),
		2:  proto.StrVal(c.Name),
		3:  proto.U32(uint32(c.State)),
		4:  proto.U64(started),
		5:  proto.U32(uint32(rules.Format)),
		6:  proto.U32(durationPreset),
		7:  proto.U32(uint32(c.MaxMembers)),
		8:  proto.StrVal(c.MapKey),
		9:  proto.U32(rules.Options[0]),
		10: proto.U64(uint64(rules.EntryFee)),
		11: proto.U32(uint32(rules.Currency)),
		12: proto.U32(1),
		13: proto.U32(uint32(rules.MinLevel)),
		14: proto.U32(uint32(rules.MaxLevel)),
		15: proto.U32(rules.Options[1]),
		16: proto.U32(uint32(rules.RigClass)),
		17: proto.U32(rules.Options[2]),
		18: proto.U32(uint32(rules.RigType)),
		19: proto.U32(rules.Options[3]),
		20: proto.U32(uint32(rules.RodType)),
		21: proto.U32(uint32(rules.WinCond)),
		22: proto.Args(proto.S("1"), fish...),
		23: competitionMemberList(c),
		24: proto.U64(uint64(store.CompetitionPrizePool(c))),
		25: proto.F32(commission),
		26: proto.StrVal(rules.Region),
		27: proto.U32(0),
		28: proto.U32(0),
		29: proto.U32(rules.Options[4]),
		30: proto.U32(uint32(rules.RodPower)),
	})
}

func validCompetitionWinCond(v int64) bool { return v >= 1 && v <= 11 }

func hCompetitionList(ctx *Ctx) ([]byte, bool) {
	empty := func() ([]byte, bool) {
		return encodeCompetitionValue(ctx, proto.Args(proto.S("3")))
	}
	db := competitionDB(ctx)
	if db == nil {
		return empty()
	}
	dbCtx, cancelDB := newDBContext()
	rows, err := db.ListCompetitions(dbCtx, nil)
	cancelDB()
	if err != nil {
		ctx.Log.Error("6/1 竞赛列表查询失败", "err", err)
		return empty()
	}
	items := make([]*proto.Value, 0, len(rows))
	for _, c := range rows {
		if c.State == store.CompetitionFinished || c.State == store.CompetitionAborted {
			continue
		}
		items = append(items, buildCompetitionObject(c))
	}
	return encodeCompetitionValue(ctx, proto.Args(proto.S("3"), items...))
}

func hCompetitionLoad(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	dbCtx, cancelDB := newDBContext()
	c, err := db.CompetitionForUser(dbCtx, ctx.Sess.Userid)
	cancelDB()
	if err != nil {
		ctx.Log.Error("6/2 当前竞赛查询失败", "err", err)
		return competitionNull(ctx)
	}
	if c == nil {
		return competitionNull(ctx)
	}
	return encodeCompetitionValue(ctx, buildCompetitionObject(c))
}

func newCompetitionID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	id := hex.EncodeToString(raw[:])
	return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:], nil
}

func createCompetition(ctx *Ctx, fallbackName string, settings store.CompetitionPatch) (*store.Competition, error) {
	db := competitionDB(ctx)
	if db == nil {
		return nil, errors.New("database unavailable")
	}
	id, err := newCompetitionID()
	if err != nil {
		return nil, err
	}
	c := &store.Competition{
		ID: id, State: store.CompetitionCreated, Owner: ctx.Sess.Userid,
		CondJSON: `{"win_cond":2}`, DurationSec: defaultCompetitionDurationSec,
	}
	c.ApplyPatch(settings)
	if c.Name == "" {
		c.Name = fallbackName
	}
	dbCtx, cancelDB := newDBContext()
	createErr := db.CreateCompetition(dbCtx, c, true)
	cancelDB()
	if createErr != nil {
		return nil, createErr
	}
	dbCtx, cancelDB = newDBContext()
	defer cancelDB()
	return db.GetCompetition(dbCtx, id)
}

func hCompetitionCreate(ctx *Ctx) ([]byte, bool) {
	_, settings, valid := competitionSettings(ctx)
	if !valid {
		return competitionNull(ctx)
	}
	c, err := createCompetition(ctx, "新竞赛", settings)
	if err != nil {
		ctx.Log.Error("6/4 创建竞赛失败", "err", err)
		return competitionNull(ctx)
	}
	notifyCompetitionUpdate(ctx, c)
	if readCompetitionRules(c).EntryFee > 0 {
		notifyCompetitionBalance(ctx, ctx.Sess.Userid)
	}
	return encodeCompetitionValue(ctx, buildCompetitionObject(c))
}

func hCompetitionTestCreate(ctx *Ctx) ([]byte, bool) {
	c, err := createCompetition(ctx, "测试竞赛", store.CompetitionPatch{})
	if err != nil {
		ctx.Log.Error("6/13 创建测试竞赛失败", "err", err)
		return competitionNull(ctx)
	}
	return encodeCompetitionValue(ctx, buildCompetitionObject(c))
}

func firstCompetitionID(ctx *Ctx) string {
	strs := deepStrings(ctx.Tree)
	if len(strs) > 0 {
		return strs[0]
	}
	return ""
}

func hCompetitionJoin(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	compID := firstCompetitionID(ctx)
	if compID == "" {
		dbCtx, cancelDB := newDBContext()
		c, err := db.CompetitionForUser(dbCtx, ctx.Sess.Userid)
		cancelDB()
		if err != nil || c == nil {
			return competitionNull(ctx)
		}
		return encodeCompetitionValue(ctx, buildCompetitionObject(c))
	}
	ints := deepInts(ctx.Tree)
	var team int64
	if len(ints) > 0 && ints[len(ints)-1] >= 0 {
		team = ints[len(ints)-1]
	}
	ctxDB, cancel := newDBContext()
	defer cancel()
	c, joined, err := db.JoinCompetition(ctxDB, compID, ctx.Sess.Userid, team)
	if err != nil {
		ctx.Log.Info("6/7 加入竞赛未成功", "comp", compID, "uid", ctx.Sess.Userid, "err", err)
		if errors.Is(err, store.ErrCompetitionFull) {
			c, _ = db.GetCompetition(ctxDB, compID)
			if c != nil {
				return encodeCompetitionValue(ctx, buildCompetitionObject(c))
			}
		}
		return competitionNull(ctx)
	}
	// 生涯计数只在本轮真的新增报名行时累加：JoinCompetition 在「已报名」时
	// 返回 joined=false（幂等），重连重发不会把参赛次数刷高。
	// 不能改成「数 competition_member 行数」——退出竞赛、被踢、整场清理都会
	// DELETE 该行，那样数出来的是「当前在报名中的场次」，生涯计数会往回掉。
	if joined {
		notifyCompetitionUpdate(ctx, c)
		if readCompetitionRules(c).EntryFee > 0 {
			notifyCompetitionBalance(ctx, ctx.Sess.Userid)
		}
		marker := careerCompetitionJoinMarker(ctx.Sess.Userid, compID)
		if first, err := ctx.Sess.Srv.bumpCareerCounterOnce(
			ctxDB, ctx.Sess.Userid, careerCounterCompetitions, marker,
		); err != nil {
			ctx.Log.Warn("6/7 参赛生涯计数失败", "comp", compID, "uid", ctx.Sess.Userid, "err", err)
		} else if first {
			ctx.Log.Info("6/7 参赛生涯计数 +1", "comp", compID, "uid", ctx.Sess.Userid)
		}
	}
	return encodeCompetitionValue(ctx, buildCompetitionObject(c))
}

func afterCompetitionResponse(ctx *Ctx, push func()) {
	if ctx.ExpectResponse {
		ctx.AfterResponse(push)
	} else {
		push()
	}
}

// 测试连接或正在断开的连接可能尚未登记在在线表中，同一会话只投递一次。
func competitionSessions(ctx *Ctx, uid int64) []*Session {
	sessions := ctx.Sess.Srv.sessionsForUID(uid)
	if ctx.Sess.Userid == uid {
		for _, s := range sessions {
			if s == ctx.Sess {
				return sessions
			}
		}
		sessions = append(sessions, ctx.Sess)
	}
	return sessions
}

func notifyCompetitionBalance(ctx *Ctx, uid int64) {
	afterCompetitionResponse(ctx, func() {
		for _, sess := range competitionSessions(ctx, uid) {
			sess.Push2_1()
		}
	})
}

// notifyOtherCompetitionBalances 切图响应已经带有最新档案时，只刷新其他在线会话。
func notifyOtherCompetitionBalances(ctx *Ctx, uid int64) {
	afterCompetitionResponse(ctx, func() {
		for _, sess := range competitionSessions(ctx, uid) {
			if sess != ctx.Sess {
				sess.Push2_1()
			}
		}
	})
}

func notifyCompetitionUpdate(ctx *Ctx, c *store.Competition) {
	afterCompetitionResponse(ctx, func() {
		body := proto.Args524(buildCompetitionObject(c))
		for _, m := range c.Members {
			for _, sess := range competitionSessions(ctx, m.UID) {
				sess.Push(6, 16, body)
			}
		}
		if c.State == store.CompetitionAborted {
			// 切图清理只通知发起人。主动解散由退赛事务提供原报名名单。
			ids := c.RemovedUIDs
			if len(ids) == 0 {
				ids = []int64{ctx.Sess.Userid}
			}
			for _, uid := range ids {
				for _, sess := range competitionSessions(ctx, uid) {
					sess.Push(6, 16, body)
				}
			}
		}
	})
}

// 6/17 按推送契约携带比赛和成果。确认成绩只通知本人，避免其他人再次弹窗。
func notifyCompetitionDeparture(ctx *Ctx, c *store.Competition, standings []competitionStanding) {
	if c.State != store.CompetitionFinished {
		notifyCompetitionUpdate(ctx, c)
	}
	afterCompetitionResponse(ctx, func() {
		body := proto.Args524(buildCompetitionObject(c), buildCompetitionResultsObject(c.State, standings))
		for _, uid := range c.RemovedUIDs {
			for _, sess := range competitionSessions(ctx, uid) {
				sess.Push(6, 17, body)
				if c.State != store.CompetitionFinished && readCompetitionRules(c).EntryFee > 0 {
					sess.Push2_1()
				}
			}
		}
	})
}

// 只有明确的空参数才能使用当前比赛，解码失败或未知参数不能影响报名。
func competitionNoArgs(ctx *Ctx) bool {
	return ctx.Tree == nil && len(ctx.Body) == 0 || ctx.Tree.IsKind(proto.KindNull) ||
		ctx.Tree.IsKind(proto.KindArgs) && ctx.Tree.ArgCount() == 0
}

func currentCompetitionID(dbCtx context.Context, ctx *Ctx) string {
	c, err := competitionDB(ctx).CompetitionForUser(dbCtx, ctx.Sess.Userid)
	if err != nil {
		ctx.Log.Error("当前竞赛查询失败", "uid", ctx.Sess.Userid, "err", err)
	}
	if c == nil {
		return ""
	}
	return c.ID
}

func hCompetitionLeave(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	dbCtx, cancelDB := newDBContext()
	defer cancelDB()
	uid := ctx.Sess.Userid
	compID := firstCompetitionID(ctx)
	if compID == "" {
		if !competitionNoArgs(ctx) {
			ctx.Log.Warn("6/8 未识别退赛参数", "decoded", ctx.DecodeOK, "args", ctx.Tree.ArgCount())
			return competitionNull(ctx)
		}
		compID = currentCompetitionID(dbCtx, ctx)
		if compID == "" {
			return competitionNull(ctx)
		}
	}
	if c, err := db.LeaveCompetition(dbCtx, compID, uid); err != nil {
		ctx.Log.Info("6/8 退出竞赛未成功", "comp", compID, "uid", uid, "err", err)
	} else if c != nil && len(c.RemovedUIDs) > 0 {
		var standings []competitionStanding
		if c.State == store.CompetitionFinished {
			standings, err = ctx.Sess.Srv.buildCompetitionStandings(dbCtx, c)
			if err != nil {
				ctx.Log.Warn("6/8 读取成绩失败", "err", err)
			}
		}
		notifyCompetitionDeparture(ctx, c, standings)
	}
	return competitionNull(ctx)
}

func hCompetitionReady(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	dbCtx, cancelDB := newDBContext()
	defer cancelDB()
	compID, ready := firstCompetitionID(ctx), true
	if ctx.Tree.IsKind(proto.KindArgs) && ctx.Tree.ArgCount() == 1 && ctx.Tree.Items[0].IsKind(proto.KindBool) {
		compID, ready = currentCompetitionID(dbCtx, ctx), ctx.Tree.Items[0].Bool
	}
	if arg := ctx.Tree.ArgItem(0); ctx.Tree.ArgCount() == 1 && arg.IsKind(proto.KindU32) && arg.Num == 0x0e {
		compID = currentCompetitionID(dbCtx, ctx)
	}
	if compID == "" {
		return competitionNull(ctx)
	}
	c, changed, err := db.SetCompetitionReady(dbCtx, compID, ctx.Sess.Userid, ready)
	if err != nil {
		ctx.Log.Info("6/10 设置准备失败", "comp", compID, "uid", ctx.Sess.Userid, "err", err)
	} else if changed {
		notifyCompetitionUpdate(ctx, c)
	}
	return competitionNull(ctx)
}

func hCompetitionChangeTeam(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil || !ctx.Tree.IsKind(proto.KindArgs) {
		return competitionNull(ctx)
	}
	dbCtx, cancel := newDBContext()
	defer cancel()
	var id string
	switch ctx.Tree.ArgCount() {
	case 1:
		id = currentCompetitionID(dbCtx, ctx)
	case 2:
		id = ctx.Tree.ArgItem(0).StrOr()
	}
	team := ctx.Tree.ArgItem(ctx.Tree.ArgCount() - 1)
	if id == "" || !team.IsKind(proto.KindU32) || team.Num > 2 {
		return competitionNull(ctx)
	}
	c, changed, err := db.SetCompetitionTeam(dbCtx, id, ctx.Sess.Userid, int64(team.Num))
	if err != nil {
		ctx.Log.Info("6/9 换队失败", "comp", id, "err", err)
	} else if changed {
		notifyCompetitionUpdate(ctx, c)
	}
	return competitionNull(ctx)
}

func hCompetitionStart(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	dbCtx, cancelDB := newDBContext()
	defer cancelDB()
	compID := firstCompetitionID(ctx)
	if competitionNoArgs(ctx) {
		compID = currentCompetitionID(dbCtx, ctx)
	}
	if compID == "" {
		return competitionNull(ctx)
	}
	c, err := db.StartCompetition(dbCtx, compID, ctx.Sess.Userid)
	if err != nil {
		ctx.Log.Info("6/12 开始竞赛失败", "comp", compID, "uid", ctx.Sess.Userid, "err", err)
	} else {
		notifyCompetitionUpdate(ctx, c)
	}
	return competitionNull(ctx)
}

func hCompetitionKick(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	compID := firstCompetitionID(ctx)
	ints := deepInts(ctx.Tree)
	if compID == "" || len(ints) == 0 {
		return competitionNull(ctx)
	}
	target := ints[0]
	dbCtx, cancelDB := newDBContext()
	c, err := db.KickCompetitionMember(dbCtx, compID, ctx.Sess.Userid, target)
	cancelDB()
	if err != nil {
		ctx.Log.Info("6/6 踢人失败", "comp", compID, "actor", ctx.Sess.Userid, "target", target, "err", err)
		return competitionNull(ctx)
	}
	if len(c.RemovedUIDs) > 0 {
		notifyCompetitionDeparture(ctx, c, nil)
	}
	return encodeCompetitionValue(ctx, buildCompetitionObject(c))
}

func hCompetitionChange(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	compID, patch, valid := competitionSettings(ctx)
	if !valid {
		return competitionNull(ctx)
	}
	dbCtx, cancelDB := newDBContext()
	defer cancelDB()
	// 4.0.25034 的编辑面板会重新构造比赛设置，未携带原场次 ID。
	// 仅完整的比赛对象可回落到当前报名，显式过期 ID 不能改动新场次。
	if compID == "" && findObj(ctx.Tree, "idmlhhjaepi") != nil {
		compID = currentCompetitionID(dbCtx, ctx)
	}
	if compID == "" {
		return competitionNull(ctx)
	}
	c, err := db.UpdateCompetition(dbCtx, compID, ctx.Sess.Userid, patch)
	if err != nil {
		ctx.Log.Info("6/5 修改竞赛失败", "comp", compID, "uid", ctx.Sess.Userid, "err", err)
		return competitionNull(ctx)
	}
	notifyCompetitionUpdate(ctx, c)
	if c.FeeChanged {
		notifyCompetitionBalance(ctx, ctx.Sess.Userid)
	}
	return encodeCompetitionValue(ctx, buildCompetitionObject(c))
}

func hCompetitionTestJoin(ctx *Ctx) ([]byte, bool) {
	db := competitionDB(ctx)
	if db == nil {
		return competitionNull(ctx)
	}
	dbCtx, cancelDB := newDBContext()
	c, err := db.CompetitionForUser(dbCtx, ctx.Sess.Userid)
	cancelDB()
	if err != nil || c == nil {
		return competitionNull(ctx)
	}
	return encodeCompetitionValue(ctx, buildCompetitionObject(c))
}
