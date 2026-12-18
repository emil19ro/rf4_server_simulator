package gameserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"rf4server/internal/proto"
)

// The assistant is a virtual contact, not a player account or an administrator.
const fishQueryContactUID int64 = 2147483647
const fishQueryContactName = "查鱼助手"

func hSocialMembers(ctx *Ctx) ([]byte, bool) {
	s := ctx.Sess.Srv
	level, channel := s.currentLevel(ctx.Sess.Userid), sessChannel(ctx.Sess).Name
	ids := []uint32{uint32(fishQueryContactUID), uint32(gearAssistantUID)}
	seen := map[int64]bool{fishQueryContactUID: true, gearAssistantUID: true}
	for _, peer := range s.locationPeers(level, channel) {
		if peer != nil && !peer.Closed() && peer.Userid > 0 && !seen[peer.Userid] {
			ids = append(ids, uint32(peer.Userid))
			seen[peer.Userid] = true
		}
	}
	sort.Slice(ids[2:], func(i, j int) bool { return ids[i+2] < ids[j+2] })
	ctx.Log.Debug("location_chat_members", "level", level,
		"channel", channel, "player_count", len(ids)-2)
	return encodeSocialTree(ctx, proto.U32Arr(ids))
}

const fishQueryHelp = "发送：鱼名 [地图]\n例如：河鲈；河鲈 下通古斯卡河。\n鱼名支持拼音前缀，如“圆腹”或“yuanfu”；多种匹配直接取第一种。\n默认当前地图，按路亚、手杆、底钓分组推荐，每组最多三条方案（区域、鱼饵和钓法）。仅支持已核对坐标的地图；按当前条件估算理论条/小时，不含客户端等待、非实际鱼获。\n查询一般很快；复杂地图请预留约3秒，结果通过个人消息返回。\n\n" +
	"计算说明：单竿、单饵无窝料，先粗筛区域再配饵，不保证全图最优。区域估算不逐点计算水深、底质和水流。\n" +
	"水陆说明：优先用中心与四角五点粗筛，缺表时依次参考本图水域标记和渔获落点。混合格可能含陆地。\n" +
	"可达说明：有本图水域数据时，区域只表示格内有水域依据；水域数据不足时不推荐区域。区域不保证人能走到岸边或抛得到；无路、无桥、不能涉水的地方到不了。回复里的距离是按最近一次位置上报算的直线距离与地图坐标差，不是路线，也不是可达承诺。\n" +
	"理论速率不含客户端等待、占竿、搏鱼、收鱼、重抛及落水就位保护，不是实际鱼获或未来一小时预测。"
const fishQueryBudget = 3 * time.Second
const fishQueryTimeoutReply = "查询超时（计算预算3秒），请稍后重试。"

func (s *Server) fishQueryReply(ctx context.Context, sess *Session, text string) (reply string) {
	defer func() {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reply = fishQueryTimeoutReply
		}
	}()
	args := strings.Fields(text)
	if len(args) == 0 || text == "帮助" || text == "菜单" || strings.EqualFold(text, "help") {
		return fishQueryHelp
	}
	if args[0] == "查鱼" || args[0] == "查询" {
		args = args[1:]
	}
	if len(args) == 0 || len(args) > 2 {
		return fishQueryHelp
	}
	// The contact queries the whole species, without a trophy-grade filter.
	req := FishQueryRequest{UID: sess.Userid, Map: s.currentLevel(sess.Userid), Grade: 1}
	var err error
	req.Fish, err = s.resolveFishQuerySpecies(ctx, args[0])
	if err != nil {
		return err.Error()
	}
	if len(args) == 2 {
		req.Map, err = s.resolveFishQueryMap(ctx, args[1])
		if err != nil {
			return err.Error()
		}
	}
	if s.tunableF("fish_weight_cap", 0) > 0 || s.tunableF("hook_entry_cap", 0) > 0 {
		st := s.stateFor(req.UID)
		st.mu.Lock()
		req.Gear = st.GearGuid
		st.mu.Unlock()
	}
	result, err := s.QueryFish(ctx, req)
	if err != nil {
		if errors.Is(err, errFishQueryRegionMapUnsupported) {
			return err.Error()
		}
		if errors.Is(err, errFishQueryWaterInvalid) {
			s.log.Warn("查鱼水陆数据无效", "err", err)
			return errFishQueryWaterInvalid.Error()
		}
		s.log.Warn("查鱼失败", "uid", req.UID, "err", err)
		if ctx.Err() != nil {
			return fishQueryTimeoutReply
		}
		if req.Gear == "" && (s.tunableF("fish_weight_cap", 0) > 0 || s.tunableF("hook_entry_cap", 0) > 0) {
			return "装备限重已开启，请先拿起要使用的鱼竿再查询。"
		}
		return "暂时无法查询，请确认地图和鱼种后重试。"
	}
	playerLevel := s.currentLevel(sess.Userid)
	return formatFishQueryReplyWithPlayer(s.speciesZhName(ctx, req.Fish), result, s.fishQueryPlayerPosition(sess.Userid, sess.ID, playerLevel), playerLevel)
}

func formatFishQueryReply(fishName string, result *FishQueryResponse) string {
	return formatFishQueryReplyWithPlayer(fishName, result, fishQueryPlayerRef{}, "")
}

// fishQueryPlayerRef 是回复里可用的玩家位置。3/9 上报的是场景相对世界坐标
// （已减场景原点、未除以 5），换算与边界见 docs/fish-query-coordinates.md。
// 位置只在本次会话的进程内状态里，不落库；没有上报过就不给出距离。
type fishQueryPlayerRef struct {
	x, z float64
	ok   bool
}

// fishQueryPlayerPosition 只读已存在的钓鱼状态，不建状态、不重排咬钩定时器、
// 不写玩家数据，保持查鱼路径只读。任一竿有本次会话、当前地图上报的位置即可。
func (s *Server) fishQueryPlayerPosition(uid int64, sessionID uint64, currentLevel string) fishQueryPlayerRef {
	if sessionID == 0 || currentLevel == "" {
		return fishQueryPlayerRef{}
	}
	s.fishMu.Lock()
	rods := s.fishStates[uid]
	states := make([]*FishState, 0, len(rods))
	for _, st := range rods {
		if st != nil {
			states = append(states, st)
		}
	}
	s.fishMu.Unlock()
	for _, st := range states {
		// 只读：用内嵌 Mutex 而非 st.mu，避免 fishStateMutex.Unlock 的快照比较
		// 在查鱼这条只读路径上触发落库。互斥范围与 st.mu 相同。
		st.mu.Mutex.Lock()
		x, z, has := st.PosX, st.PosZ, st.HasPos
		posSessionID, posLevel := st.PosSessionID, st.PosLevel
		st.mu.Mutex.Unlock()
		if has && posSessionID == sessionID && posLevel == currentLevel &&
			validFishQueryCoordinate(x) && validFishQueryCoordinate(z) {
			return fishQueryPlayerRef{x: x, z: z, ok: true}
		}
	}
	return fishQueryPlayerRef{}
}

// formatFishQueryReplyWithPlayer 在区域行后追加玩家相对位置。playerLevel 非空且
// 与方案地图相同时才输出：3/9 是玩家当前场景的相对坐标，跨图比较没有意义。
func formatFishQueryReplyWithPlayer(fishName string, result *FishQueryResponse, ref fishQueryPlayerRef, playerLevel string) string {
	fishName = fishQueryName(fishName)
	if len(result.Plans) == 0 {
		return fishName + "\n当前地图、当前条件没有可行方案，可指定其他地图。"
	}
	lines := []string{result.Plans[0].MapName + " · " + fishName}
	reference := ""
	uniform := false
	unknownWater := false
	missingFamily := false
	for _, family := range fishQueryFamilyRenderOrder {
		plans := make([]FishQueryPlan, 0, fishQueryPlansPerFamily)
		for _, plan := range result.Plans {
			if fishQueryFamilyForRig(plan.RigType) == family {
				plans = append(plans, plan)
			}
		}
		if len(plans) == 0 {
			if family != fishQueryFamilyOther {
				missingFamily = true
			}
			continue
		}
		if len(plans) > fishQueryPlansPerFamily {
			plans = plans[:fishQueryPlansPerFamily]
		}
		lines = append(lines, "【"+family.label()+"】")
		for i, plan := range plans {
			method := fishQueryMethodLabel(plan)
			if plan.Action == "drift" {
				method += "·顺水漂流"
			} else if plan.Action == "jig" {
				method += "·阶梯"
			} else if plan.Action == "steady" && plan.LureLayer == lureSurfaceLayer {
				method += "·表水收线"
			}
			bait := plan.BaitName
			if plan.EquivalentBaits > 1 {
				bait = fmt.Sprintf("%s（同效饵 %d 个）", bait, plan.EquivalentBaits)
			}
			lines = append(lines, fmt.Sprintf("%d. %s · %s · 理论 %.2f条/小时", i+1, bait, method, plan.TheoreticalPerHour))
			if plan.Region != nil && !result.WaterFiltered {
				unknownWater = true
			} else if plan.Region != nil {
				lines = append(lines, "   "+formatFishQueryRegion(*plan.Region))
				if ref.ok && playerLevel != "" && plan.Map == playerLevel {
					if offset, ok := formatFishQueryPlayerOffset(*plan.Region, ref); ok {
						lines = append(lines, "   "+offset)
					}
				}
			} else if plan.X != nil && plan.Z != nil {
				point := fmt.Sprintf("   世界落点 X %.1f / Z %.1f", *plan.X, *plan.Z)
				if sonarChartLevel(plan.Map) {
					if spot := seaGuideSpotForPoint(*plan.X, *plan.Z); spot > 0 {
						point += fmt.Sprintf("（%d米钓点）", spot)
					}
				}
				if plan.Zone > 0 {
					point += fmt.Sprintf("（声呐区%d）", plan.Zone)
				}
				lines = append(lines, point)
			} else if reference == "" && len(plan.References) > 0 {
				reference = plan.References[0].Coordinate
			}
			uniform = uniform || plan.CoordinateKind == "region_uniform"
		}
	}
	if reference != "" {
		lines = append(lines, "攻略参考点："+reference+"（未参与概率计算）")
	}
	if unknownWater {
		lines = append(lines, "本图水域数据不足，暂不推荐区域，仅供选饵和钓法参考。")
	}
	if uniform {
		lines = append(lines, "鱼群分布未开启，不推荐区域。")
	}
	if missingFamily {
		lines = append(lines, "仅列出当前条件下有可行方案的钓法。")
	}
	lines = append(lines, "理论速率不计搏鱼、收鱼时间。")
	return strings.Join(lines, "\n")
}

// formatFishQueryPlayerOffset 给出玩家到区域最近点的水平直线距离与地图坐标差。
// 3/9 上报的是场景相对世界坐标（已减原点、未除以 5），区域边界是同一场景的连续
// 显示坐标，所以玩家显示坐标 = 上报值 / 5，直线距离 = 5 × hypot(显示坐标差)。
// 这里只做几何换算，不含地形连通性、岸线或抛距；解释统一放在游戏帮助里。
func formatFishQueryPlayerOffset(region FishQueryRegion, ref fishQueryPlayerRef) (string, bool) {
	if !ref.ok || !validFishQueryCoordinate(region.MinX) || !validFishQueryCoordinate(region.MinZ) ||
		!validFishQueryCoordinate(region.MaxX) || !validFishQueryCoordinate(region.MaxZ) ||
		region.MaxX < region.MinX || region.MaxZ < region.MinZ {
		return "", false
	}
	px, pz := ref.x/fishQueryWorldUnitsPerMapUnit, ref.z/fishQueryWorldUnitsPerMapUnit
	if !validFishQueryCoordinate(px) || !validFishQueryCoordinate(pz) {
		return "", false
	}
	// 区域左闭右开，取闭包上的最近点：玩家已在格内时距离为 0。
	nx := math.Min(math.Max(px, region.MinX), region.MaxX)
	nz := math.Min(math.Max(pz, region.MinZ), region.MaxZ)
	dx, dz := nx-px, nz-pz
	meters := fishQueryWorldUnitsPerMapUnit * math.Hypot(dx, dz)
	if !validFishQueryCoordinate(meters) {
		return "", false
	}
	return fmt.Sprintf("距你约 %.0f 米（地图差 X %s / Z %s，直线）", meters, formatFishQueryDelta(dx), formatFishQueryDelta(dz)), true
}

func formatFishQueryDelta(v float64) string {
	rounded := math.Round(v*10) / 10
	if rounded == 0 {
		return "0"
	}
	return fmt.Sprintf("%+.1f", rounded)
}

func formatFishQueryRegion(r FishQueryRegion) string {
	var labels [4]string
	approx := ""
	for i, value := range [4]float64{r.MinX, r.MinZ, r.MaxX, r.MaxZ} {
		rounded := math.Round(value*100) / 100
		if math.Abs(rounded-value) > 1e-9 {
			approx = "约"
		}
		labels[i] = strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", rounded), "0"), ".")
	}
	return fmt.Sprintf("区域%s %s:%s～%s:%s（上限不含）", approx, labels[0], labels[1], labels[2], labels[3])
}

func fishQueryMethodLabel(plan FishQueryPlan) string {
	switch plan.RigType {
	case 1:
		return "浮钓"
	case 12:
		return "底钓"
	case 5:
		return "路亚"
	case 50:
		return "海钓铁板"
	case 51:
		return "海钓软饵"
	case 52:
		return "海钓鱼肉"
	case 55:
		return "海钓底钓"
	}
	return plan.RigName
}

func (s *Server) receiveFishQuery(ctx *Ctx, text string) ([]byte, bool) {
	if !ctx.ExpectResponse {
		return nil, true
	}
	parent, cancelPush := ctx.Sess.newPushContext()
	queryCtx, cancelQuery := context.WithTimeout(parent, fishQueryBudget)
	text = strings.TrimSpace(text)
	reply := fishQueryHelp
	if len([]rune(text)) <= 100 {
		reply = s.fishQueryReply(queryCtx, ctx.Sess, text)
	}
	cancelQuery()
	cancelPush()
	c, cancel := ctx.Sess.newPushContext()
	defer cancel()
	tx, err := beginEconomyTx(c, s.DB)
	if err != nil {
		ctx.ReplyFailure("System.IO.IOException", "查询回复保存失败")
		return nil, true
	}
	defer func() { _ = tx.Rollback() }()
	id, err := insertContactReply(c, tx, ctx.Sess.Userid, fishQueryContactUID, reply)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		ctx.ReplyFailure("System.IO.IOException", "查询回复保存失败")
		return nil, true
	}
	ctx.AfterResponse(func() {
		mailCtx, cancel := ctx.Sess.newPushContext()
		defer cancel()
		s.notifyMail(mailCtx, ctx.Sess.Userid, id)
	})
	return []byte{0}, true
}
