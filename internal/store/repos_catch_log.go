package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"time"
)

func execCatchLog(ctx context.Context, q dbtx, query string, args ...any) error {
	_, err := q.ExecContext(ctx, query, args...)
	return err
}

// CatchLogInsert 记录一次新增钓获；入护重试由 KeepFishingCatch 按鱼 GUID 去重。
// 钓法快照未知（0）时使用，正常钓获请用 CatchLogInsertTackle。
func (d *DB) CatchLogInsert(ctx context.Context, uid int64, loc string, spot int64, fishKey, nameZh string, weightG int64, lengthM float64, source, bait string, grade, xp, silver int64, locLevel string) error {
	return d.CatchLogInsertTackle(ctx, uid, loc, spot, fishKey, nameZh, weightG, lengthM,
		source, bait, grade, xp, silver, locLevel, 0)
}

// CatchLogInsertTackle 同上，并写入钓法大类快照（1=浮钓 2=路亚 3=底钓 11=海钓，0=未知）。
// 321 统计的浮钓/路亚/底钓纪录卡与竿/钓组聚合按该列分族，缺快照只能回退旧口径。
func (d *DB) CatchLogInsertTackle(ctx context.Context, uid int64, loc string, spot int64, fishKey, nameZh string, weightG int64, lengthM float64, source, bait string, grade, xp, silver int64, locLevel string, tackleCat int64) error {
	var identifier [16]byte
	if _, err := rand.Read(identifier[:]); err != nil {
		return err
	}
	// 保留亚秒精度，避免同秒事件排序退化；记录卡时间可精确到 100ns。
	ts := float64(time.Now().UnixNano()) / 1e9
	return execCatchLog(ctx, d.SQL, `
		INSERT INTO catch_log(ts, loc, spot, fish_key, name_zh, weight_g, length_m, source,
		                      bait, grade, xp, silver, loc_level, uid, catch_guid, tackle_cat)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ts, loc, spot, fishKey, nameZh, weightG, lengthM, source,
		bait, grade, xp, silver, locLevel, uid, fmt.Sprintf("%x", identifier), tackleCat)
}

// 恢复记录不写钓法和钩子，沿用库默认值。冲突交给恢复事务处理。
func insertRestoredCatchLogTx(ctx context.Context, tx *sql.Tx, uid int64, level, loc string, now float64, r CatchRecord, guid string) error {
	return execCatchLog(ctx, tx, `INSERT INTO catch_log(ts,loc,spot,fish_key,name_zh,weight_g,length_m,source,bait,grade,xp,silver,loc_level,uid,catch_guid)
			VALUES(?,?,0,?,?,?,?,?,'',?,0,0,?,?,?)`,
		now, loc, r.FishKey, r.NameZh, r.WeightG, r.LengthM, restoredRecordSource, r.Grade, level, uid, guid)
}

// 入护补插与结算的 source 都是 SQL 字面量，结算额外保存钩子、竿和钓组快照。
func catchLogFishArgs(uid int64, r CatchRecord, tackleCat int64) []any {
	return []any{r.TS, r.Loc, r.Spot, r.FishKey, r.NameZh, r.WeightG, r.LengthM,
		r.Bait, r.Grade, r.XP, r.Silver, r.LocLevel, uid, r.GUID, tackleCat}
}

func insertKeptCatchLogTx(ctx context.Context, tx *sql.Tx, e *KeepnetEntry, xp, silver int64) error {
	args := catchLogFishArgs(e.UID, CatchRecord{
		TS: e.TS, Loc: e.KeepLoc, Spot: e.KeepSpot, FishKey: e.Species, NameZh: e.NameZh,
		WeightG: e.WeightG, LengthM: e.LengthM, Bait: e.KeepBait, Grade: e.Cat,
		XP: xp, Silver: silver, LocLevel: e.KeepLevel, GUID: e.EchoGUID,
	}, e.TackleCat)
	return execCatchLog(ctx, tx, `INSERT INTO catch_log(
			ts,loc,spot,fish_key,name_zh,weight_g,length_m,source,bait,grade,xp,silver,loc_level,uid,catch_guid,tackle_cat)
			VALUES(?,?,?,?,?,?,?,'keep',?,?,?,?,?,?,?,?)
			ON CONFLICT(uid,source,catch_guid) WHERE catch_guid IS NOT NULL DO NOTHING`, args...)
}

// InsertSettledCatchLogTx 在结算事务中写入 source='catch'，重放时保留首条记录。
func InsertSettledCatchLogTx(ctx context.Context, tx *sql.Tx, uid int64, r CatchRecord, tackleCat int64, hook string, rodType, rodPower, rigType int64) error {
	args := append(catchLogFishArgs(uid, r, tackleCat), hook, rodType, rodPower, rigType)
	return execCatchLog(ctx, tx, `INSERT INTO catch_log(
		ts,loc,spot,fish_key,name_zh,weight_g,length_m,source,bait,grade,xp,silver,loc_level,uid,catch_guid,tackle_cat,hook,rod_type,rod_power,rig_type)
		VALUES(?,?,?,?,?,?,?,'catch',?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(uid,source,catch_guid) WHERE catch_guid IS NOT NULL DO NOTHING`, args...)
}

// CompetitionCatch 只保留计分与成果面板需要的钓获时快照。
type CompetitionCatch struct {
	FishKey                               string
	WeightG, Grade                        int64
	LocLevel                              string
	TackleCat, RodType, RodPower, RigType int64
}

func (d *DB) CompetitionCatchRecords(ctx context.Context, c *Competition, until float64) (map[int64][]CompetitionCatch, error) {
	return competitionCatches(ctx, d.SQL, c, until)
}

func competitionCatches(ctx context.Context, q dbtx, c *Competition, until float64) (map[int64][]CompetitionCatch, error) {
	rows, err := q.QueryContext(ctx, `SELECT l.uid,l.fish_key,l.weight_g,COALESCE(l.grade,0),COALESCE(l.loc_level,''),
		l.tackle_cat,l.rod_type,l.rod_power,l.rig_type FROM competition_member m
		JOIN catch_log l ON l.uid=m.uid WHERE m.comp_id=? AND l.ts>=? AND l.ts<?
		AND l.source IN ('catch','keep','release') AND l.weight_g>0 AND l.fish_key<>''
		ORDER BY l.uid,l.ts,l.id`, c.ID, c.StartedTS, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64][]CompetitionCatch)
	for rows.Next() {
		var uid int64
		var r CompetitionCatch
		if err := rows.Scan(&uid, &r.FishKey, &r.WeightG, &r.Grade, &r.LocLevel, &r.TackleCat, &r.RodType, &r.RodPower, &r.RigType); err != nil {
			return nil, err
		}
		out[uid] = append(out[uid], r)
	}
	return out, rows.Err()
}
