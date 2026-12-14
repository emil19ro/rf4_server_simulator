package gameserver

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"rf4server/internal/proto"
	"rf4server/internal/store"
	"rf4server/internal/wiregen"
)

// 507.f3 的 2 在 4.0.25034 工坊中显示为 2 游戏小时。
const workshopLineHours = 2

func workshopSeconds(lines int) int64 {
	return int64(gameMinutesToRealDuration(int64(lines)*workshopLineHours*60) / time.Second)
}

type workshopJob struct {
	GUID, ItemID string
	WorkshopID   string
	Due          int64 // 玩家累计在线秒数，不是 Unix 时间
	Silver, Gold int64
	Original     [32]byte
	Fields       string
	Durability   float64
	Performance  *store.ReelPerformance
}

func workshopKey(uid int64, guid string) string {
	return fmt.Sprintf("workshop:%d:%s", uid, guid)
}

func workshopResultKey(uid int64, guid string) string {
	return fmt.Sprintf("workshop-result:%d:%s", uid, guid)
}

// 21/1 一次查出在修装备，避免逐件查询或加载整份完工快照。
func (s *Session) workshopKeys(ctx context.Context) (map[string]bool, error) {
	prefix := workshopKey(s.Userid, "")
	rows, err := s.Srv.DB.SQL.QueryContext(ctx, "SELECT k FROM kv WHERE k GLOB ?", prefix+"*")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := make(map[string]bool)
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys[strings.TrimPrefix(k, prefix)] = true
	}
	return keys, rows.Err()
}

// 容器、槽位和所属钓组仍以完工时的记录为准，不能拿付款时的旧树覆盖新磨损。
func workshopOriginal(row *store.Item) [32]byte {
	return sha256.Sum256([]byte(fmt.Sprintf("%s:%g:%g:%s", row.ItemID, row.Durability, row.Workmanship, row.FieldsJSON)))
}

func workshopMinutes(seconds int64) int64 {
	return int64(math.Ceil(float64(seconds) * gameMinutesPerRealSecond))
}

// 客户端按 307.f13.f0 加上档案到达后的游戏分钟读取维修时间。
// 与世界时钟使用不同的原点。只影响显示，完工仍以累计在线秒数为准。
type workshopClockAnchor struct {
	base int64
	at   time.Time
}

func (s *Session) resetWorkshopClock(base int64) {
	s.workshopClock.Store(&workshopClockAnchor{base: base, at: time.Now()})
}

func (s *Session) workshopMinute(played int64, now time.Time) int64 {
	if s != nil {
		if a := s.workshopClock.Load(); a != nil {
			return a.base + int64(max(0, now.Sub(a.at).Seconds())*gameMinutesPerRealSecond)
		}
	}
	return profileMinutes(played)
}

// 2/1 会重置客户端档案时钟，同时重发所有在修装备，防止旧工单跟着跳时。
func (s *Session) refreshWorkshopTimers(ctx context.Context) {
	keys, err := s.workshopKeys(ctx)
	if err != nil {
		s.log.Warn("工坊刷新倒计时失败", "err", err)
		return
	}
	if len(keys) > 0 {
		s.Push4_22ItemGUIDs(slices.Sorted(maps.Keys(keys)))
	}
}

// 旧工单没有记录店名，优先匹配所在地图的通用工坊。
func (s *Server) workshopStoreID(uid int64, requested string) string {
	repairMultiplierOnce.Do(loadRepairMultipliers)
	if _, ok := repairStoreDefs[requested]; ok {
		return requested
	}
	level := s.currentLevel(uid)
	var fallback string
	for id, def := range repairStoreDefs {
		if def.MapKey == level && len(def.Brands) == 0 && (fallback == "" || id < fallback) {
			fallback = id
		}
	}
	return fallback
}

// 4.0.25034 付款和悬停都把时效对象强转为 jgjlgegndbk (135)。
// 只发基类 mfmloicehnn (134) 虽能画出数字，但两处均抛 InvalidCastException。
func projectWorkshopTimer(out *proto.Value, storeID string, start, seconds int64) bool {
	idx := fieldIdxByCS(out.Class, "bkmnbppciao")
	if idx < 0 || idx >= len(out.Fields) || seconds <= 0 {
		return false
	}
	out.Fields[idx].Val = wiregen.MustMakeObj("lcjcffibmbi", map[int]*proto.Value{
		0: proto.StrVal(storeID),
		1: proto.U32(1),
		2: proto.U32(uint32(start)),
		3: proto.U32(uint32(workshopMinutes(seconds))),
	})
	if i := fieldIdxByCS(out.Class, csStateEnum); i >= 0 && i < len(out.Fields) {
		out.Fields[i].Num = ptrU64(out.Fields[i].U64() &^ brokenItemFlagBit)
	}
	bumpCreatedTicks(out.Fields, out.Class)
	return true
}

func (s *Server) workshopJob(ctx context.Context, uid int64, guid string) (*workshopJob, error) {
	raw, _, err := s.DB.KVGet(ctx, workshopKey(uid, guid))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var job workshopJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		return nil, err
	}
	return &job, nil
}

func (s *Server) projectActiveWorkshop(ctx context.Context, row *store.Item, out *proto.Value) error {
	if row.WireClass != "dgjinoebdop" && row.WireClass != "cnolibojkao" {
		return nil
	}
	job, err := s.workshopJob(ctx, row.UID, row.GUID)
	if err != nil || job == nil {
		return err
	}
	played, err := s.DB.PlaySecondsChecked(ctx, row.UID)
	if err != nil {
		return err
	}
	start := s.liveSessionByUID(row.UID).workshopMinute(played, time.Now())
	projectWorkshopTimer(out, s.workshopStoreID(row.UID, job.WorkshopID), start, job.Due-played)
	return nil
}

func workshopCurrentItem(c *Ctx, row *store.Item, newJob *workshopJob, played int64) ([]byte, bool) {
	out, err := c.Sess.Srv.ItemToTree(c.Sess.pushCtx(), row)
	if err != nil {
		return nil, false
	}
	// 首次付款在入队前编码，重复提交则由 ItemToTree 读取旧工单。
	if newJob != nil && !projectWorkshopTimer(out, newJob.WorkshopID, c.Sess.workshopMinute(played, time.Now()), newJob.Due-played) {
		return nil, false
	}
	body, err := proto.EncodeValue(out, c.Sess.Table())
	return body, err == nil
}

func (s *Session) workshopProgress(item string, seconds int64) {
	name := s.Srv.chatItemName(s.pushCtx(), item)
	minutes := workshopMinutes(seconds)
	s.pushSystemChat(fmt.Sprintf(s.Srv.chatText("workshop.remaining"), name, minutes/60, minutes%60))
}

func (s *Session) workshopPending(c *Ctx, guid string) (bool, error) {
	ctx := s.pushCtx()
	job, err := s.Srv.workshopJob(ctx, s.Userid, guid)
	if err != nil || job == nil {
		return false, err
	}
	if err = s.flushPlaytime(time.Now()); err != nil {
		return false, err
	}
	played, err := s.Srv.DB.PlaySecondsChecked(ctx, s.Userid)
	if err != nil {
		return false, err
	}
	if played >= job.Due {
		c.AfterResponse(func() { s.tickWorkshop(time.Now()) })
	} else {
		c.AfterResponse(func() { s.workshopProgress(job.ItemID, job.Due-played) })
	}
	return true, nil
}

func queueWorkshop(c *Ctx, row, result *store.Item, perf *store.ReelPerformance, lines int, silver, gold int64, useGold bool) ([]byte, bool) {
	s := c.Sess
	ctx := s.pushCtx()
	seconds := workshopSeconds(lines)
	if err := s.flushPlaytime(time.Now()); err != nil {
		return nil, false
	}
	played, err := s.Srv.DB.PlaySecondsChecked(ctx, s.Userid)
	if err != nil {
		return nil, false
	}
	if useGold {
		silver = 0
	} else {
		gold = 0
	}
	var storeID string
	if ids := treeStrs(c.Tree); len(ids) > 0 {
		storeID = ids[0]
	}
	job := workshopJob{GUID: row.GUID, ItemID: row.ItemID, WorkshopID: s.Srv.workshopStoreID(s.Userid, storeID),
		Due: played + seconds, Silver: silver, Gold: gold,
		Original: workshopOriginal(row), Fields: result.FieldsJSON, Durability: result.Durability, Performance: perf}
	body, ok := workshopCurrentItem(c, row, &job, played)
	if !ok {
		return nil, false
	}
	raw, err := json.Marshal(job)
	if err != nil {
		return nil, false
	}
	tx, err := beginEconomyTx(ctx, s.Srv.DB)
	if err != nil {
		return nil, false
	}
	defer tx.Rollback()
	current, err := getOwnedItemTx(ctx, tx, s.Userid, row.GUID)
	if err != nil || workshopOriginal(current) != job.Original {
		return nil, false
	}
	if err = applyWalletTx(ctx, tx, s.Userid, -silver, -gold, "workshop_part", "", row.GUID, ""); err != nil {
		return nil, false
	}
	// 唯一键同时拦截不同 call_id 并发提交；插入失败时连同扣费一起回滚。
	if _, err = tx.ExecContext(ctx, "INSERT INTO kv(k,v) VALUES(?,?)", workshopKey(s.Userid, row.GUID), string(raw)); err != nil {
		c.Log.Warn("工坊登记工单失败", "err", err)
		return nil, false
	}
	// 同一装备再次送修时，不再把它放进上一单的完工列表。
	if _, err = tx.ExecContext(ctx, "DELETE FROM kv WHERE k=?", workshopResultKey(s.Userid, row.GUID)); err != nil {
		return nil, false
	}
	if err = tx.Commit(); err != nil {
		return nil, false
	}
	c.Log.Info("工坊已接单", "guid", shortGUID(row.GUID), "parts", lines, "online_seconds", seconds, "silver", silver, "gold", gold)
	c.AfterResponse(func() {
		s.Push2_1() // 档案及按新基准计算的 4/22 在修物品
		s.workshopProgress(job.ItemID, seconds)
	})
	return body, true
}

// 保活时只检查当前玩家的工单。无工单时不增加在线时长落库频率。
func (s *Session) tickWorkshop(now time.Time) {
	if s == nil || s.closed.Load() || s.Srv == nil || s.Srv.DB == nil || s.Userid == 0 {
		return
	}
	ctx := s.pushCtx()
	db := s.Srv.DB
	rows, err := db.SQL.QueryContext(ctx, "SELECT v FROM kv WHERE k GLOB ?", workshopKey(s.Userid, "*"))
	if err != nil {
		s.log.Warn("工坊查询工单失败", "err", err)
		return
	}
	var pending []string
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			break
		}
		pending = append(pending, raw)
	}
	rows.Close()
	if err != nil || rows.Err() != nil {
		s.log.Warn("工坊读取工单失败", "err", errors.Join(err, rows.Err()))
		return
	}
	if len(pending) == 0 || s.closed.Load() || s.flushPlaytime(now) != nil {
		return
	}
	played, err := db.PlaySecondsChecked(ctx, s.Userid)
	if err != nil {
		return
	}
	for _, raw := range pending {
		var job workshopJob
		if err := json.Unmarshal([]byte(raw), &job); err != nil {
			s.log.Warn("工坊工单解析失败", "err", err)
			continue
		}
		if played < job.Due {
			continue
		}
		if err := s.finishWorkshop(ctx, job, raw); err != nil {
			s.log.Warn("工坊完工失败，保留工单重试", "guid", shortGUID(job.GUID), "err", err)
		}
	}
}

func (s *Session) finishWorkshop(ctx context.Context, job workshopJob, raw string) error {
	db := s.Srv.DB
	storeID := s.Srv.workshopStoreID(s.Userid, job.WorkshopID)
	tx, err := beginEconomyTx(ctx, db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// 只消费检查过的那一单，避免旧会话误删新订单。
	res, err := tx.ExecContext(ctx, "DELETE FROM kv WHERE k=? AND v=?", workshopKey(s.Userid, job.GUID), raw)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	row, err := getOwnedItemTx(ctx, tx, s.Userid, job.GUID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	refund := row == nil || workshopOriginal(row) != job.Original
	if refund {
		if err = applyWalletTx(ctx, tx, s.Userid, job.Silver, job.Gold, "workshop_refund", "", job.GUID, ""); err != nil {
			return err
		}
	} else {
		fields, err := FieldsFromJSON(job.Fields)
		if err != nil {
			return err
		}
		bumpCreatedTicks(fields, row.WireClass)
		row.FieldsJSON, err = FieldsToJSON(fields)
		if err != nil {
			return err
		}
		row.Durability = job.Durability
		if err = db.UpdateItemFieldsTx(ctx, tx, row.GUID, row.FieldsJSON, row.Qty, row.Durability, row.Workmanship, row.RigGUID); err != nil {
			return err
		}
		if job.Performance != nil {
			if err = db.UpsertReelPerformanceTx(ctx, tx, *job.Performance); err != nil {
				return err
			}
		}
		// 只登记提示，不复制装备。Due 随每次送修递增，旧响应不能清除下一单。
		result := fmt.Sprintf("%s:%d", storeID, job.Due)
		if _, err = tx.ExecContext(ctx, "INSERT INTO kv(k,v) VALUES(?,?)", workshopResultKey(s.Userid, job.GUID), result); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.log.Info("工坊工单结束", "guid", shortGUID(job.GUID), "refunded", refund)
	if s.closed.Load() || s.tunnel == nil {
		return nil
	}
	name := s.Srv.chatItemName(ctx, job.ItemID)
	if refund {
		if row != nil {
			if tree, err := s.Srv.ItemToTree(ctx, row); err == nil {
				bumpCreatedTicks(tree.Fields, tree.Class)
				s.Push4_22Trees([]*proto.Value{tree})
			}
		}
		s.Push2_1()
		s.pushSystemChat(fmt.Sprintf(s.Srv.chatText("workshop.refunded"), name))
	} else {
		s.Push4_22ItemGUIDs([]string{job.GUID})
		s.pushSystemChat(fmt.Sprintf(s.Srv.chatText("workshop.complete"), name))
	}
	return nil
}
