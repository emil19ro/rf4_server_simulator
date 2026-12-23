package gameserver

import (
	"context"
	"fmt"
	"math/rand"

	"rf4server/internal/i18n"
	"rf4server/internal/proto"
	"rf4server/internal/wiregen"
)

// speciesZhName 返回鱼种中文名（loc_wiki_fish.fish_zh）；缺名回退 key。
func (s *Server) speciesZhName(ctx context.Context, key string) string {
	if s == nil || s.DB == nil || key == "" {
		return key
	}
	var name string
	err := s.DB.SQL.QueryRowContext(ctx,
		`SELECT COALESCE(NULLIF(fish_zh,''),?) FROM loc_wiki_fish WHERE fish_key=? LIMIT 1`,
		key, key).Scan(&name)
	if err != nil || name == "" {
		return key
	}
	return name
}

// formatWeightG 将克重格式化为聊天提示用的显示文本。
func formatWeightG(g int64) string {
	if g >= 1000 {
		return fmt.Sprintf("%.2fkg", float64(g)/1000.0)
	}
	return fmt.Sprintf("%dg", g)
}

// gradeMessageID selects display text without changing the fish grade.
func gradeMessageID(grade int64) i18n.MessageID {
	switch grade {
	case 2:
		return msgGradeQualified
	case 3:
		return msgGradeTrophy
	case 4:
		return msgGradeSuperTrophy
	}
	return msgGradeOrdinary
}

// fishLandedText 钓获结算提示文本（KV 模板未启用时的降级文案）：
// 达标（Grade 2，超绿旗未到黄旗）及以上、以及破纪录必报；未达标鱼由结算卡
// 展示，聊天不播报。空串表示不播报。
func (s *Server) fishLandedText(f *RolledFish, newRecord bool) string {
	if s == nil || f == nil {
		return ""
	}
	dbCtx, cancelDB := newDBContext()
	name := s.speciesChatName(dbCtx, f.Species)
	cancelDB()
	weight := formatWeightG(f.WeightG)
	switch {
	case f.Grade >= 2:
		text := fmt.Sprintf(s.chatText(msgFishLanded), s.chatText(gradeMessageID(f.Grade)), name, weight)
		if newRecord {
			text += s.chatText(msgFishNewRecord)
		}
		return text
	}
	return ""
}

// fishReleasedText 放生提示文本；奖杯/蓝冠附档位。
func (s *Server) fishReleasedText(f *RolledFish) string {
	if s == nil || f == nil {
		return ""
	}
	dbCtx, cancelDB := newDBContext()
	name := s.speciesChatName(dbCtx, f.Species)
	cancelDB()
	weight := formatWeightG(f.WeightG)
	if f.Grade >= 3 {
		return fmt.Sprintf(s.chatText(msgFishReleasedGrade), s.chatText(gradeMessageID(f.Grade)), name, weight)
	}
	return fmt.Sprintf(s.chatText(msgFishReleased), name, weight)
}

// fishAnnouncementKind 返回落地播报使用的聊天模板类型；0 表示不发模板。
// 25=超级稀有（Grade>=4 蓝冠）、26=稀有（Grade 3 奖杯）、3=达标（Grade 2，
// 重量超过绿旗但未到黄旗）；未达标（Grade 1）一律不播报。
func fishAnnouncementKind(grade int64) int {
	switch {
	case grade >= 4:
		return 25
	case grade == 3:
		return 26
	case grade == 2:
		return 3
	}
	return 0
}

// fishLandedKV 构造上鱼播报的 401.f4 参数：键1 为中文鱼名（客户端查不到
// 鱼种 key 时按原样显示），键2 为重量克（客户端按克/公斤显示）。档位前缀
// 由客户端模板补：k25 蓝冠“超级稀有鱼{0},{1}”（深橘红）、k26 奖杯
// “稀有鱼 {0} ， {1}”（橘黄）、kind3 达标无前缀（蓝色）。
func (s *Server) fishLandedKV(f *RolledFish) *proto.Value {
	dbCtx, cancelDB := newDBContext()
	name := s.speciesChatName(dbCtx, f.Species)
	cancelDB()
	if name == "" {
		name = f.Species
	}
	return fishTVKv(name, f.WeightG)
}

// notifyFishLanded 保留达标、奖杯和蓝冠模板。普通鱼仅向同区其他玩家播报。
func (s *Server) notifyFishLanded(sess *Session, f *RolledFish, newRecord bool) {
	if sess == nil || f == nil {
		return
	}
	kind := fishAnnouncementKind(f.Grade)
	if kind == 0 {
		s.announceFishingToPeers(sess, f, "")
		return
	}
	level := f.LocLevel
	if level == "" {
		level = s.currentLevel(sess.Userid)
	}
	channel := f.LocChannel
	if channel == "" {
		channel = sessChannel(sess).Name
	}
	peers := s.locationPeers(level, channel)
	if len(peers) == 0 && !sess.Closed() && s.currentLevel(sess.Userid) == level && sessChannel(sess).Name == channel {
		peers = append(peers, sess)
	}
	if len(peers) == 0 {
		return
	}
	text := ""
	kv := s.tunableF("fish_tv_kv", 1) != 0
	messageKind := 0
	params := proto.Null()
	if kv {
		messageKind, text, params = kind, "", s.fishLandedKV(f)
	} else {
		text = s.fishLandedText(f, newRecord)
	}
	message := wiregen.MustMakeObj("lfbdbaffeai", map[int]*proto.Value{
		0: proto.U32(uint32(messageKind)),
		1: proto.StrVal(text),
		2: proto.U32(uint32(sess.Userid)),
		3: proto.U64(uint64(proto.WindowsFiletimeNow())),
		4: params,
	})
	body := proto.Args524(message, proto.StrVal(""), proto.U32(locationPlayerCount(peers)))
	for _, peer := range peers {
		peer.queueLocationPush(level, channel, 27, body)
	}
}

// notifyFishKept 入护播报已永久停用：结算卡已经展示入护结果，
// 聊天里再补一条白色“入护：…”只是重复信息，未达标/达标鱼都不再发。
func (s *Server) notifyFishKept(sess *Session, f *RolledFish) {
	if sess == nil || f == nil {
		return
	}
}

// notifyFishReleased 放生播报。
func (s *Server) notifyFishReleased(sess *Session, f *RolledFish) {
	if sess == nil {
		return
	}
	if text := s.fishReleasedText(f); text != "" {
		sess.pushSystemChat(text)
	}
}

// Escape reasons are domain identifiers shared by official templates and chat messages.
var escapeReasons = map[string]struct {
	kind      int
	messageID i18n.MessageID
}{
	"脱钩离开":   {7, msgEscapeUnhooked},
	"断主线":    {6, msgEscapeMainLine},
	"断子线":    {30, msgEscapeLeader},
	"断竿":     {5, msgEscapeRod},
	"渔线轮超载":  {4, msgEscapeReel},
	"钓组组件断裂": {10, msgEscapeComponent},
	"牙齿咬断钓组": {10, msgEscapeTeeth},
	"泄力失效":   {7, msgEscapeDragFailure},
	"泄力打滑":   {7, msgEscapeDragSlip},
	"剪线跑鱼":   {7, msgEscapeLineCut},
}

// fishEscapeTaunts 跑鱼语气词池：随机抽一条拼进跑鱼提示。
var fishEscapeTaunts = []i18n.MessageID{
	msgTauntBadLuck,
	msgTauntGotAway,
	msgTauntAlmostCaught,
	msgTauntLostGrip,
	msgTauntWeakGear,
	msgTauntCleverFish,
	msgTauntWastedEffort,
	msgTauntSoClose,
	msgTauntAgain,
	msgTauntNoCatch,
	msgTauntNextTime,
}

// notifyFishEscape 跑鱼提示：类型3（蓝色 KV 模板），文案带随机语气词，
// 重量走键2（客户端模板句尾自动显示“X 克/公斤”）。
// fish_escape_taunt=0 或没有在途鱼体时回退官方原因模板。
func (s *Server) notifyFishEscape(sess *Session, f *RolledFish, reason string) {
	if s == nil || sess == nil {
		return
	}
	officialKind := 7
	if info, ok := escapeReasons[reason]; ok {
		officialKind = info.kind
	}
	if f == nil || s.tunableF("fish_escape_taunt", 1) == 0 {
		sess.pushChatProbe(27, officialKind, "", nil)
		return
	}
	weight := int64(0)
	name := ""
	tier := ""
	if f != nil {
		if f.WeightG > 0 {
			weight = f.WeightG
		}
		dbCtx, cancelDB := newDBContext()
		name = s.speciesChatName(dbCtx, f.Species)
		cancelDB()
		if name == "" {
			name = f.Species
		}
		if f.Grade >= 4 {
			tier = s.chatText(msgEscapeSuperTrophy)
		} else if f.Grade == 3 {
			tier = s.chatText(msgEscapeTrophy)
		}
	}
	taunt := fishEscapeTaunts[rand.Intn(len(fishEscapeTaunts))]
	// 客户端 KV 模板恒在文案末尾追加“X 克/公斤”（缺键2 显示“0 克”），
	// 服务端无法把重量插到句子中间。想让重量紧跟鱼名，只能把鱼名放到句尾：
	//   "这都能跑！你的 稀有 丁鱵" + 客户端追加 " 1.5 千克"
	text := fmt.Sprintf(s.chatText(msgFishEscapedTaunt), tier, name, s.chatText(taunt), s.chatEscapeReason(reason))
	sess.pushChatProbe(27, 3, "", fishTVKv(text, weight))
}

// notifyLureSpit 路亚叼住吐出（14/12 f0=1，咬饵未咬钩）的可选播报。
//
// 与真脱钩播报刻意分成两条路径：官方模板表（4/5/6/7/10/30）没有「吐饵」载体，
// 复用 notifyFishEscape 会把从未挂牢的鱼播成跑鱼、玩家也分不清「咬饵没咬钩」
// 和「搏鱼期跑鱼」（能力契约 settlement-and-idempotency §3）。这里只发一条
// 蓝色 KV 自由文案，说的是「叼了一口饵又吐了」，重量照旧走键 2 由客户端追加。
// 不计 escapes、不触发大鱼脱钩补偿——那些口径只属于真脱钩。
func (s *Server) notifyLureSpit(sess *Session, f *RolledFish) {
	if s == nil || sess == nil || f == nil {
		return
	}
	weight := int64(0)
	if f.WeightG > 0 {
		weight = f.WeightG
	}
	dbCtx, cancelDB := newDBContext()
	name := s.speciesChatName(dbCtx, f.Species)
	cancelDB()
	if name == "" {
		name = f.Species
	}
	tier := ""
	if f.Grade >= 4 {
		tier = s.chatText(msgEscapeSuperTrophy)
	} else if f.Grade == 3 {
		tier = s.chatText(msgEscapeTrophy)
	}
	text := fmt.Sprintf(s.chatText(msgLureSpit), tier, name)
	sess.pushChatProbe(27, 3, "", fishTVKv(text, weight))
}
