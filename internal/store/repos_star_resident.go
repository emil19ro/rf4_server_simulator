package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	StarResidentRemoved = 0
	StarResidentInPool  = 1
)

type StarResident struct {
	FishID, Species, Name, Owner, Place string
	UID, WeightG, Grade, Catches        int64
	LengthM, TS                         float64
	State                               int
	LastCatchAt                         int64
}

// FishID 标识同一尾居民，CatchGUID 标识某位玩家的这一次钓获。
type StarResidentCatch struct {
	FishID, CatchGUID, Bait string
	UID, CaughtAt, WeightG  int64
	LengthM                 float64
}

const residentSelect = `SELECT fish_id,species,name,owner,place,uid,weight_g,grade,catches,length_m,created_ts,state,last_catch_ts FROM star_resident`

func scanResident(row interface{ Scan(...any) error }) (*StarResident, error) {
	var r StarResident
	if err := row.Scan(&r.FishID, &r.Species, &r.Name, &r.Owner, &r.Place, &r.UID, &r.WeightG, &r.Grade, &r.Catches, &r.LengthM, &r.TS, &r.State, &r.LastCatchAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func (d *DB) StarResidentGet(ctx context.Context, id string) (*StarResident, error) {
	return scanResident(d.SQL.QueryRowContext(ctx, residentSelect+" WHERE fish_id=?", id))
}

func namedFishPlacePrefix(place string) string {
	place = strings.TrimSpace(place)
	body, ok := strings.CutPrefix(place, "level_")
	if !ok {
		return sublocPrefix(place)
	}
	num, _, _ := strings.Cut(body, "_")
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 {
		return ""
	}
	return "level_" + fmt03(n) + "_"
}

func (d *DB) StarResidentList(ctx context.Context, place string) ([]*StarResident, error) {
	return d.residents(ctx, place, "")
}

func (d *DB) StarResidentCandidates(ctx context.Context, place, species string) ([]*StarResident, error) {
	if species == "" {
		return nil, nil
	}
	return d.residents(ctx, place, species)
}

func (d *DB) residents(ctx context.Context, place, species string) ([]*StarResident, error) {
	q := residentSelect + " WHERE state=1"
	var args []any
	if species != "" {
		q += " AND species=? AND weight_g>0 AND length_m>0"
		args = append(args, species)
	}
	rows, err := d.SQL.QueryContext(ctx, q+" ORDER BY fish_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	place = strings.TrimSpace(place)
	prefix := ""
	if strings.HasPrefix(place, "level_") {
		prefix = namedFishPlacePrefix(place)
	}
	var out []*StarResident
	for rows.Next() {
		r, err := scanResident(rows)
		if err != nil {
			return nil, err
		}
		if r.Place == place || (species != "" && r.Place == "") || (prefix != "" && namedFishPlacePrefix(r.Place) == prefix) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

func (d *DB) StarResidentHistoryList(ctx context.Context, id string) ([]StarResidentCatch, error) {
	rows, err := d.SQL.QueryContext(ctx, `SELECT catch_guid,uid,caught_ts,weight_g,length_m,bait FROM star_resident_catch
  WHERE fish_id=? ORDER BY caught_ts,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StarResidentCatch
	for rows.Next() {
		c := StarResidentCatch{FishID: id}
		if err := rows.Scan(&c.CatchGUID, &c.UID, &c.CaughtAt, &c.WeightG, &c.LengthM, &c.Bait); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) StarResidentInsert(ctx context.Context, r *StarResident, first *StarResidentCatch) error {
	return d.withTx(ctx, func(tx *sql.Tx) error { return StarResidentInsertTx(ctx, tx, r, first) })
}

func StarResidentInsertTx(ctx context.Context, tx *sql.Tx, r *StarResident, first *StarResidentCatch) error {
	catches, last := r.Catches, int64(0)
	if first != nil {
		catches, last = 1, first.CaughtAt
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO star_resident(fish_id,species,name,owner,place,uid,weight_g,grade,catches,length_m,created_ts,updated_ts,last_catch_ts)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(fish_id) DO NOTHING`,
		r.FishID, r.Species, r.Name, r.Owner, r.Place, r.UID, r.WeightG, r.Grade, catches, r.LengthM, r.TS, time.Now().Unix(), last)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("named fish %s already exists", r.FishID)
	}
	if first != nil {
		_, err = insertResidentCatch(ctx, tx, r.FishID, first)
	}
	return err
}

func insertResidentCatch(ctx context.Context, tx *sql.Tx, id string, c *StarResidentCatch) (bool, error) {
	res, err := tx.ExecContext(ctx, `INSERT INTO star_resident_catch(fish_id,catch_guid,uid,caught_ts,weight_g,length_m,bait)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(fish_id,uid,catch_guid) DO NOTHING`, id, c.CatchGUID, c.UID, c.CaughtAt, c.WeightG, c.LengthM, c.Bait)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// StarResidentCatchTimeTx 只取本次结算的时间，历史体型和饵来自捕获快照。
// 旧 pending 可能未写结算行，届时保留调用方给出的时间。
func StarResidentCatchTimeTx(ctx context.Context, tx *sql.Tx, c *StarResidentCatch) error {
	var ts float64
	err := tx.QueryRowContext(ctx, `SELECT ts FROM catch_log WHERE uid=? AND source IN ('catch','keep') AND catch_guid=? ORDER BY ts LIMIT 1`, c.UID, c.CatchGUID).Scan(&ts)
	if err == sql.ErrNoRows {
		return nil
	}
	if err == nil && ts > 0 {
		c.CaughtAt = int64(ts)
	}
	return err
}

// StarResidentNoteCatchTx 在放生回执事务内按当前体型增长。历史始终写钓获时的快照。
func StarResidentNoteCatchTx(ctx context.Context, tx *sql.Tx, id, place string, c *StarResidentCatch, growth float64) error {
	var weight int64
	var length float64
	if err := tx.QueryRowContext(ctx, `SELECT weight_g,length_m FROM star_resident WHERE fish_id=? AND state=1`, id).Scan(&weight, &length); err != nil {
		return err
	}
	added, err := insertResidentCatch(ctx, tx, id, c)
	if err != nil || !added {
		return err
	}
	next := weight + max(int64(1), int64(math.Round(float64(weight)*growth)))
	if weight > 0 {
		length = math.Round(length*math.Cbrt(float64(next)/float64(weight))*1e5) / 1e5
	}
	_, err = tx.ExecContext(ctx, `UPDATE star_resident SET weight_g=?,length_m=?,catches=catches+1,
 place=COALESCE(NULLIF(?,''),place),last_catch_ts=?,updated_ts=? WHERE fish_id=? AND state=1`,
		next, length, place, c.CaughtAt, time.Now().Unix(), id)
	return err
}

func starResidentNoteKeepTx(ctx context.Context, tx *sql.Tx, e *KeepnetEntry) error {
	c := &StarResidentCatch{UID: e.UID, CatchGUID: e.EchoGUID, CaughtAt: int64(e.TS), WeightG: e.WeightG, LengthM: e.LengthM, Bait: e.KeepBait}
	if err := StarResidentCatchTimeTx(ctx, tx, c); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE star_resident SET state=0,last_catch_ts=?,updated_ts=? WHERE fish_id=? AND state=1`, c.CaughtAt, time.Now().Unix(), e.StarResidentID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("明星居民已被留下")
	}
	_, err = insertResidentCatch(ctx, tx, e.StarResidentID, c)
	return err
}
