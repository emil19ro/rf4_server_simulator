package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

var ErrCompetitionFee = errors.New("invalid competition entry fee, balance or quota")
var ErrCompetitionEligibility = errors.New("competition eligibility not met")

type competitionTerms struct {
	Fee      int64  `json:"entry_fee"`
	Currency int64  `json:"currency"`
	Region   string `json:"region"`
	Format   int64  `json:"format"`
	MinLevel int64  `json:"min_level"`
	MaxLevel int64  `json:"max_level"`
}

func termsFor(c *Competition) (competitionTerms, error) {
	var r competitionTerms
	if c.CondJSON != "" {
		if err := json.Unmarshal([]byte(c.CondJSON), &r); err != nil {
			return r, err
		}
	}
	if r.Fee < 0 || r.Currency < 0 || r.Currency > 1 || r.MinLevel < 0 || r.MaxLevel < 0 ||
		(r.MaxLevel > 0 && r.MinLevel > r.MaxLevel) || (r.Fee > 0 && r.Format > 1) ||
		(r.Currency == 1 && (r.Region == "" || strings.EqualFold(r.Region, "GL"))) {
		return r, ErrCompetitionFee
	}
	return r, nil
}

func competitionPool(r competitionTerms, n int64) (int64, error) {
	if n < 0 || (n > 0 && r.Fee > math.MaxInt64/n) {
		return 0, ErrCompetitionFee
	}
	total := r.Fee * n
	if r.Currency == 1 {
		return total, nil
	}
	return total/100*85 + total%100*85/100, nil
}

func CompetitionPrizePool(c *Competition) int64 {
	r, err := termsFor(c)
	if err != nil {
		return 0
	}
	pool, _ := competitionPool(r, int64(len(c.Members)))
	return pool
}

func competitionDay(now time.Time) string {
	if now.Hour() < 8 {
		now = now.AddDate(0, 0, -1)
	}
	return now.Format("2006-01-02")
}
func competitionSpentKey(uid int64, day string) string {
	return fmt.Sprintf("comp_fee_spent_%d_%s", uid, day)
}

func competitionQuota(ctx context.Context, q KVReader, uid int64, now time.Time) (int64, error) {
	var kind, expires, spent int64
	err := q.QueryRowContext(ctx, `SELECT membership,COALESCE(membership_exp,0),
		COALESCE((SELECT v FROM kv WHERE k=?),0) FROM profile WHERE uid=?`, competitionSpentKey(uid, competitionDay(now)), uid).Scan(&kind, &expires, &spent)
	if err != nil {
		return 0, err
	}
	limit := int64(5000)
	if MembershipAt(kind, expires, now.Unix()).Active {
		limit = 30000
	}
	return max(0, limit-max(0, spent)), nil
}

func (d *DB) CompetitionFeeRemaining(ctx context.Context, uid int64) (int64, error) {
	return competitionQuota(ctx, d.SQL, uid, time.Now())
}

func adjustCompetitionSpent(ctx context.Context, tx *sql.Tx, uid int64, day string, delta int64) error {
	key := competitionSpentKey(uid, day)
	var spent int64
	err := tx.QueryRowContext(ctx, kvGetSQL, key).Scan(&spent)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	return KVSetTx(ctx, tx, key, strconv.FormatInt(max(0, spent+delta), 10))
}

func competitionBalanceTx(ctx context.Context, tx *sql.Tx, uid int64, id, kind string, currency, delta int64) error {
	if delta == 0 {
		return nil
	}
	silver, gold := delta, int64(0)
	if currency == 1 {
		silver, gold = 0, delta
	}
	now := time.Now().Unix()
	res, err := tx.ExecContext(ctx, `UPDATE profile SET silver=silver+?,gold=gold+?,updated_ts=?
		WHERE uid=? AND silver>=? AND gold>=? AND silver<=? AND gold<=?`, silver, gold, now, uid,
		max(0, -silver), max(0, -gold), math.MaxInt64-max(0, silver), math.MaxInt64-max(0, gold))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrCompetitionFee
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO txn(uid,ts,kind,silver_delta,gold_delta,note) VALUES(?,?,?,?,?,?)`, uid, now, kind, silver, gold, id)
	return err
}

func checkCompetitionEligibility(ctx context.Context, tx *sql.Tx, uid int64, r competitionTerms) error {
	if r.MinLevel <= 1 && (r.MaxLevel == 0 || r.MaxLevel >= 80) && r.Currency == 0 {
		return nil
	}
	var level int64
	var region string
	if err := tx.QueryRowContext(ctx, "SELECT level,COALESCE(region,'CN') FROM profile WHERE uid=?", uid).Scan(&level, &region); err != nil {
		return err
	}
	if level < r.MinLevel || (r.MaxLevel > 0 && level > r.MaxLevel) || (r.Currency == 1 && !strings.EqualFold(region, r.Region)) {
		return ErrCompetitionEligibility
	}
	return nil
}

func chargeCompetitionTx(ctx context.Context, tx *sql.Tx, c *Competition, uid int64) error {
	r, err := termsFor(c)
	if err != nil {
		return err
	}
	if err := checkCompetitionEligibility(ctx, tx, uid, r); err != nil {
		return err
	}
	if r.Fee == 0 {
		return nil
	}
	now := time.Now()
	day := competitionDay(now)
	if r.Currency == 0 {
		left, err := competitionQuota(ctx, tx, uid, now)
		if err != nil {
			return err
		}
		if left < r.Fee {
			return ErrCompetitionFee
		}
		if err := adjustCompetitionSpent(ctx, tx, uid, day, r.Fee); err != nil {
			return err
		}
	}
	if err := competitionBalanceTx(ctx, tx, uid, c.ID, "competition_fee", r.Currency, -r.Fee); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE competition_member SET paid_fee=?,fee_currency=?,fee_day=? WHERE comp_id=? AND uid=?`, r.Fee, r.Currency, day, c.ID, uid)
	return err
}

// 退款只认实际扣款，跨 08:00 取消也返还原限额日，旧存档默认无已扣费用。
func refundCompetitionTx(ctx context.Context, tx *sql.Tx, id string, uid int64) error {
	var fee, currency int64
	var day string
	if err := tx.QueryRowContext(ctx, `SELECT paid_fee,fee_currency,fee_day FROM competition_member WHERE comp_id=? AND uid=?`, id, uid).Scan(&fee, &currency, &day); err != nil {
		return err
	}
	if fee <= 0 {
		return nil
	}
	if err := competitionBalanceTx(ctx, tx, uid, id, "competition_refund", currency, fee); err != nil {
		return err
	}
	if currency == 0 {
		if err := adjustCompetitionSpent(ctx, tx, uid, day, -fee); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE competition_member SET paid_fee=0,fee_currency=0,fee_day='' WHERE comp_id=? AND uid=?`, id, uid)
	return err
}
