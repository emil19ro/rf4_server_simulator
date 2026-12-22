package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// gpdlbgpjhac 表示竞赛状态。
const (
	CompetitionAborted      int64 = 0
	CompetitionRegistration int64 = 1
	CompetitionRunning      int64 = 2
	CompetitionFinished     int64 = 3
	CompetitionCreated      int64 = 5
)

var (
	ErrCompetitionNotFound      = errors.New("competition not found")
	ErrCompetitionFull          = errors.New("competition full")
	ErrCompetitionForbidden     = errors.New("competition owner permission required")
	ErrCompetitionState         = errors.New("competition state does not allow this operation")
	ErrCompetitionNotMember     = errors.New("competition member required")
	ErrCompetitionOwnerCannotGo = errors.New("competition owner cannot kick self")
)

type Competition struct {
	FeeChanged  bool // 仅本次编辑实际修改过收费，用于刷新档案。
	ID          string
	Name        string
	State       int64
	Owner       int64
	MapKey      string
	MaxMembers  int64
	CondJSON    string
	CreatedTS   float64
	DurationSec int64
	StartedTS   float64
	FinishedTS  float64
	Members     []CompetitionMember
	RemovedUIDs []int64 // 仅本次离场或确认的玩家，用于提交后定向通知。
}

type CompetitionMember struct {
	UID   int64
	Team  int64
	Ready bool
}

type CompetitionResult struct {
	CompID      string
	UID         int64
	Rank        int64
	Score       int64
	WeightG     int64
	Grade       int64
	UpdatedTS   float64
	Prize       int64
	CatchesJSON string
}

type CompetitionPatch struct {
	Name        *string
	MapKey      *string
	MaxMembers  *int64
	CondJSON    *string
	DurationSec *int64
}

// ApplyPatch 只应用允许创建者设置的比赛参数，保留服务端维护的场次和报名关系。
func (c *Competition) ApplyPatch(patch CompetitionPatch) {
	if patch.Name != nil {
		c.Name = *patch.Name
	}
	if patch.MapKey != nil {
		c.MapKey = *patch.MapKey
	}
	if patch.MaxMembers != nil {
		c.MaxMembers = *patch.MaxMembers
	}
	if patch.CondJSON != nil {
		c.CondJSON = *patch.CondJSON
	}
	if patch.DurationSec != nil && *patch.DurationSec > 0 {
		c.DurationSec = *patch.DurationSec
	}
}

const competitionCols = `id, COALESCE(name,''), state, owner, COALESCE(map_key,''),
	COALESCE(max_members,0), COALESCE(cond_json,''), COALESCE(created_ts,0),
	COALESCE(duration_sec,3600), COALESCE(started_ts,0), COALESCE(finished_ts,0)`

type competitionScanner interface {
	Scan(dest ...any) error
}

func scanCompetition(scanner competitionScanner, c *Competition, extra ...any) error {
	fields := []any{&c.ID, &c.Name, &c.State, &c.Owner, &c.MapKey,
		&c.MaxMembers, &c.CondJSON, &c.CreatedTS, &c.DurationSec, &c.StartedTS, &c.FinishedTS}
	return scanner.Scan(append(fields, extra...)...)
}

func (d *DB) ListCompetitions(ctx context.Context, state *int64) ([]*Competition, error) {
	// 一次查询拿到比赛与报名名单，未报名的比赛也保留在列表中。
	query := `SELECT ` + competitionCols + `, m.uid, m.team, m.ready
		FROM competition c LEFT JOIN competition_member m ON m.comp_id=c.id`
	var args []any
	if state != nil {
		query += " WHERE c.state=?"
		args = append(args, *state)
	}
	rows, err := d.SQL.QueryContext(ctx, query+" ORDER BY c.created_ts, c.id, m.uid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Competition, 0)
	for rows.Next() {
		c := &Competition{}
		var uid, team, ready sql.NullInt64
		if err := scanCompetition(rows, c, &uid, &team, &ready); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != c.ID {
			out = append(out, c)
		} else {
			c = out[len(out)-1]
		}
		if uid.Valid {
			c.Members = append(c.Members, CompetitionMember{UID: uid.Int64, Team: team.Int64, Ready: ready.Int64 != 0})
		}
	}
	return out, rows.Err()
}

func (d *DB) GetCompetition(ctx context.Context, compID string) (*Competition, error) {
	row := d.SQL.QueryRowContext(ctx, `SELECT `+competitionCols+` FROM competition WHERE id=?`, compID)
	c := &Competition{}
	if err := scanCompetition(row, c); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrCompetitionNotFound
		}
		return nil, err
	}
	members, err := d.competitionMembers(ctx, compID)
	if err != nil {
		return nil, err
	}
	c.Members = members
	return c, nil
}

func (d *DB) competitionMembers(ctx context.Context, compID string) ([]CompetitionMember, error) {
	rows, err := d.SQL.QueryContext(ctx, `
		SELECT uid, team, ready FROM competition_member WHERE comp_id=? ORDER BY uid`, compID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanCompetitionMembers(rows)
}

func scanCompetitionMembers(rows *sql.Rows) ([]CompetitionMember, error) {
	out := make([]CompetitionMember, 0)
	for rows.Next() {
		var m CompetitionMember
		var ready int64
		if err := rows.Scan(&m.UID, &m.Team, &ready); err != nil {
			return nil, err
		}
		m.Ready = ready != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

const currentCompetitionIDSQL = `SELECT comp_id FROM competition_member WHERE uid=? AND confirmed=0 ORDER BY rowid LIMIT 1`

func (d *DB) CompetitionForUser(ctx context.Context, uid int64) (*Competition, error) {
	var compID string
	err := d.SQL.QueryRowContext(ctx, currentCompetitionIDSQL, uid).Scan(&compID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d.GetCompetition(ctx, compID)
}

// CreateCompetition 在同一事务中写竞赛与创建者成员关系；autoJoin 时直接进入报名态。
func (d *DB) CreateCompetition(ctx context.Context, c *Competition, autoJoin bool) error {
	if c == nil || c.ID == "" {
		return fmt.Errorf("create competition: empty id")
	}
	if c.State == CompetitionAborted {
		c.State = CompetitionCreated
	}
	if c.CreatedTS <= 0 {
		c.CreatedTS = float64(time.Now().Unix())
	}
	if c.DurationSec <= 0 {
		c.DurationSec = 3600
	}
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO competition(id,name,state,owner,map_key,max_members,cond_json,created_ts,
		                       duration_sec,started_ts,finished_ts)
		VALUES(?,?,?,?,?,?,?,?,?,0,0)`,
		c.ID, c.Name, c.State, c.Owner, c.MapKey, c.MaxMembers, c.CondJSON, c.CreatedTS,
		c.DurationSec); err != nil {
		return err
	}
	if autoJoin {
		if err := checkCompetitionSlot(ctx, tx, c.Owner); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO competition_member(comp_id,uid,team,ready) VALUES(?,?,0,1)`,
			c.ID, c.Owner); err != nil {
			return err
		}
		if err := chargeCompetitionTx(ctx, tx, c, c.Owner); err != nil {
			return err
		}
		if c.State == CompetitionCreated {
			if _, err := tx.ExecContext(ctx, `UPDATE competition SET state=? WHERE id=?`,
				CompetitionRegistration, c.ID); err != nil {
				return err
			}
			c.State = CompetitionRegistration
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	c.Members = nil
	if autoJoin {
		c.Members = []CompetitionMember{{UID: c.Owner, Ready: true}}
	}
	return nil
}

func getCompetitionCoreTx(ctx context.Context, tx *sql.Tx, compID string) (*Competition, error) {
	// 所有调用方都将修改比赛。先取得写锁，再检查当前状态与报名关系。
	if _, err := tx.ExecContext(ctx, "UPDATE competition SET state=state WHERE id=?", compID); err != nil {
		return nil, err
	}
	row := tx.QueryRowContext(ctx, `SELECT `+competitionCols+` FROM competition WHERE id=?`, compID)
	c := &Competition{}
	if err := scanCompetition(row, c); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrCompetitionNotFound
		}
		return nil, err
	}
	return c, nil
}

func checkCompetitionSlot(ctx context.Context, tx *sql.Tx, uid int64) error {
	var id string
	err := tx.QueryRowContext(ctx, currentCompetitionIDSQL, uid).Scan(&id)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrCompetitionState
}

func refreshCompetitionReadyTx(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `UPDATE competition SET state=(
		SELECT CASE WHEN COUNT(*)>1 AND MIN(ready)=1 THEN ? ELSE ? END
		FROM competition_member WHERE comp_id=?) WHERE id=? AND state IN (?,?)`,
		CompetitionCreated, CompetitionRegistration, id, id, CompetitionRegistration, CompetitionCreated)
	return err
}

func competitionUIDsTx(ctx context.Context, tx *sql.Tx, id string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, "SELECT uid FROM competition_member WHERE comp_id=? ORDER BY uid", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		ids = append(ids, uid)
	}
	return ids, rows.Err()
}

// JoinCompetition 幂等加入；满员、已开始或不存在分别返回明确错误。
func (d *DB) JoinCompetition(ctx context.Context, compID string, uid, team int64) (*Competition, bool, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := getCompetitionCoreTx(ctx, tx, compID)
	if err != nil {
		return nil, false, err
	}
	var confirmed bool
	err = tx.QueryRowContext(ctx, `SELECT confirmed FROM competition_member WHERE comp_id=? AND uid=?`,
		compID, uid).Scan(&confirmed)
	if err == nil {
		if confirmed {
			return nil, false, ErrCompetitionState
		}
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		out, err := d.GetCompetition(ctx, compID)
		return out, false, err
	}
	if err != sql.ErrNoRows {
		return nil, false, err
	}
	if c.State != CompetitionCreated && c.State != CompetitionRegistration {
		return nil, false, ErrCompetitionState
	}
	var count int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM competition_member WHERE comp_id=?`, compID).Scan(&count); err != nil {
		return nil, false, err
	}
	if c.MaxMembers > 0 && count >= c.MaxMembers {
		return nil, false, ErrCompetitionFull
	}
	if err := checkCompetitionSlot(ctx, tx, uid); err != nil {
		return nil, false, err
	}
	r, err := termsFor(c)
	if err != nil {
		return nil, false, err
	}
	if _, err := competitionPool(r, count+1); err != nil {
		return nil, false, err
	}
	if team < 0 || team > 2 {
		return nil, false, ErrCompetitionState
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO competition_member(comp_id,uid,team,ready) VALUES(?,?,?,0)`,
		compID, uid, team); err != nil {
		return nil, false, err
	}
	if err := chargeCompetitionTx(ctx, tx, c, uid); err != nil {
		return nil, false, err
	}
	if c.State == CompetitionCreated {
		if _, err := tx.ExecContext(ctx, `UPDATE competition SET state=? WHERE id=?`,
			CompetitionRegistration, compID); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	out, err := d.GetCompetition(ctx, compID)
	return out, true, err
}

// SetCompetitionReady 在同一事务内同步成员准备标记与整场待开始状态。
func (d *DB) SetCompetitionReady(ctx context.Context, compID string, uid int64, ready bool) (*Competition, bool, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := getCompetitionCoreTx(ctx, tx, compID)
	if err != nil {
		return nil, false, err
	}
	if c.State != CompetitionCreated && c.State != CompetitionRegistration {
		return nil, false, ErrCompetitionState
	}
	var old int64
	if err := tx.QueryRowContext(ctx, `SELECT ready FROM competition_member WHERE comp_id=? AND uid=?`,
		compID, uid).Scan(&old); err != nil {
		if err == sql.ErrNoRows {
			return nil, false, ErrCompetitionNotMember
		}
		return nil, false, err
	}
	newReady := int64(0)
	if ready {
		newReady = 1
	}
	memberChanged := old != newReady
	if memberChanged {
		if _, err := tx.ExecContext(ctx, `UPDATE competition_member SET ready=? WHERE comp_id=? AND uid=?`,
			newReady, compID, uid); err != nil {
			return nil, false, err
		}
	}
	if err := refreshCompetitionReadyTx(ctx, tx, compID); err != nil {
		return nil, false, err
	}
	var newState int64
	if err := tx.QueryRowContext(ctx, `SELECT state FROM competition WHERE id=?`, compID).Scan(&newState); err != nil {
		return nil, false, err
	}
	changed := memberChanged || newState != c.State
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	out, err := d.GetCompetition(ctx, compID)
	return out, changed, err
}

func (d *DB) SetCompetitionTeam(ctx context.Context, compID string, uid, team int64) (*Competition, bool, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := getCompetitionCoreTx(ctx, tx, compID)
	if err != nil {
		return nil, false, err
	}
	if c.State != CompetitionCreated && c.State != CompetitionRegistration {
		return nil, false, ErrCompetitionState
	}
	res, err := tx.ExecContext(ctx, `UPDATE competition_member SET team=? WHERE comp_id=? AND uid=?`,
		team, compID, uid)
	if err != nil {
		return nil, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	if n == 0 {
		// 查询失败必须上抛：吞掉会让数据库故障伪装成「非成员」。
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM competition_member WHERE comp_id=? AND uid=?`,
			compID, uid).Scan(&exists); err != nil {
			return nil, false, err
		}
		if exists == 0 {
			return nil, false, ErrCompetitionNotMember
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	out, err := d.GetCompetition(ctx, compID)
	return out, n > 0, err
}

func deleteCompetitionTx(ctx context.Context, tx *sql.Tx, compID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM competition_result WHERE comp_id=?`, compID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM competition_member WHERE comp_id=?`, compID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM competition WHERE id=?`, compID)
	return err
}

// EndSoloWaitingCompetitionsTx 在切图事务已取得写锁后调用。旧档可能同时留有多场报名，
// 退款标记涵盖所有清理的场次，中止通知只返回 6/2 当前展示的比赛。
func EndSoloWaitingCompetitionsTx(ctx context.Context, tx *sql.Tx, uid int64) (*Competition, bool, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT `+competitionCols+`, m.comp_id=(`+currentCompetitionIDSQL+`), m.paid_fee>0
		FROM competition_member m JOIN competition c ON c.id=m.comp_id
		WHERE m.uid=? AND c.owner=m.uid AND c.state IN (?,?)
		  AND NOT EXISTS (SELECT 1 FROM competition_member other
		                  WHERE other.comp_id=m.comp_id AND other.uid<>m.uid)`,
		uid, uid, CompetitionCreated, CompetitionRegistration)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var current *Competition
	var refunded bool
	var ids []string
	for rows.Next() {
		c := &Competition{}
		var visible, paid bool
		if err := scanCompetition(rows, c, &visible, &paid); err != nil {
			return nil, false, err
		}
		refunded = refunded || paid
		if visible {
			c.State = CompetitionAborted
			current = c
		}
		ids = append(ids, c.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	for _, id := range ids {
		if err := refundCompetitionTx(ctx, tx, id, uid); err != nil {
			return nil, false, err
		}
		if err := deleteCompetitionTx(ctx, tx, id); err != nil {
			return nil, false, err
		}
	}
	return current, refunded, nil
}

// LeaveCompetition 报名期间房主取消整场，其他玩家只退自己。确认成绩保留排名和成员。
func (d *DB) LeaveCompetition(ctx context.Context, compID string, uid int64) (*Competition, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := getCompetitionCoreTx(ctx, tx, compID)
	if err != nil {
		return nil, err
	}
	var confirmed bool
	err = tx.QueryRowContext(ctx, "SELECT confirmed FROM competition_member WHERE comp_id=? AND uid=?", compID, uid).Scan(&confirmed)
	if err == sql.ErrNoRows || confirmed {
		return nil, ErrCompetitionNotMember
	}
	if err != nil {
		return nil, err
	}
	ids := []int64{uid}
	switch c.State {
	case CompetitionFinished:
		if _, err := tx.ExecContext(ctx, "UPDATE competition_member SET confirmed=1 WHERE comp_id=? AND uid=?", compID, uid); err != nil {
			return nil, err
		}
	case CompetitionRegistration, CompetitionCreated:
		if c.Owner == uid {
			ids, err = competitionUIDsTx(ctx, tx, compID)
			if err != nil {
				return nil, err
			}
		}
		for _, member := range ids {
			if err := refundCompetitionTx(ctx, tx, compID, member); err != nil {
				return nil, err
			}
		}
		if c.Owner == uid {
			if err := deleteCompetitionTx(ctx, tx, compID); err != nil {
				return nil, err
			}
			c.State = CompetitionAborted
		} else {
			if _, err := tx.ExecContext(ctx, "DELETE FROM competition_member WHERE comp_id=? AND uid=?", compID, uid); err != nil {
				return nil, err
			}
			if err := refreshCompetitionReadyTx(ctx, tx, compID); err != nil {
				return nil, err
			}
		}
	default:
		return nil, ErrCompetitionState
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if c.State != CompetitionAborted {
		c, err = d.GetCompetition(ctx, compID)
		if err != nil {
			return nil, err
		}
	}
	c.RemovedUIDs = ids
	return c, nil
}

// UpdateCompetition 只允许队长在报名阶段修改。
func (d *DB) UpdateCompetition(ctx context.Context, compID string, actor int64, patch CompetitionPatch) (*Competition, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := getCompetitionCoreTx(ctx, tx, compID)
	if err != nil {
		return nil, err
	}
	if c.Owner != actor {
		return nil, ErrCompetitionForbidden
	}
	if c.State != CompetitionCreated && c.State != CompetitionRegistration {
		return nil, ErrCompetitionState
	}
	before, err := termsFor(c)
	if err != nil {
		return nil, err
	}
	c.ApplyPatch(patch)
	after, err := termsFor(c)
	if err != nil {
		return nil, err
	}
	ids, err := competitionUIDsTx(ctx, tx, compID)
	if err != nil {
		return nil, err
	}
	if c.MaxMembers > 0 && int64(len(ids)) > c.MaxMembers {
		return nil, ErrCompetitionFull
	}
	for _, uid := range ids {
		if err := checkCompetitionEligibility(ctx, tx, uid, after); err != nil {
			return nil, err
		}
	}
	feeChanged := before.Fee != after.Fee || before.Currency != after.Currency
	if feeChanged {
		// 有其他人报名后，不能代替他们同意一笔新扣费。
		if len(ids) != 1 || ids[0] != actor {
			return nil, ErrCompetitionFee
		}
		if err := refundCompetitionTx(ctx, tx, compID, actor); err != nil {
			return nil, err
		}
		if err := chargeCompetitionTx(ctx, tx, c, actor); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE competition SET name=?, map_key=?, max_members=?, cond_json=?, duration_sec=?
		WHERE id=?`, c.Name, c.MapKey, c.MaxMembers, c.CondJSON, c.DurationSec, compID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	out, err := d.GetCompetition(ctx, compID)
	if err == nil {
		out.FeeChanged = feeChanged
	}
	return out, err
}

// KickCompetitionMember 只允许队长踢人；目标不存在时幂等成功。
func (d *DB) KickCompetitionMember(ctx context.Context, compID string, actor, target int64) (*Competition, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := getCompetitionCoreTx(ctx, tx, compID)
	if err != nil {
		return nil, err
	}
	if c.Owner != actor {
		return nil, ErrCompetitionForbidden
	}
	if target == actor {
		return nil, ErrCompetitionOwnerCannotGo
	}
	if c.State != CompetitionCreated && c.State != CompetitionRegistration {
		return nil, ErrCompetitionState
	}
	if err := refundCompetitionTx(ctx, tx, compID, target); err != nil {
		if err != sql.ErrNoRows {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return d.GetCompetition(ctx, compID)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM competition_member WHERE comp_id=? AND uid=?`,
		compID, target); err != nil {
		return nil, err
	}
	if err := refreshCompetitionReadyTx(ctx, tx, compID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	out, err := d.GetCompetition(ctx, compID)
	if err == nil {
		out.RemovedUIDs = []int64{target}
	}
	return out, err
}

// StartCompetition 只允许队长开始，并从报名态原子切到进行态。
func (d *DB) StartCompetition(ctx context.Context, compID string, actor int64) (*Competition, error) {
	return d.startCompetition(ctx, compID, actor, false)
}

func (d *DB) StartSoloCompetition(ctx context.Context, compID string, actor int64) (*Competition, error) {
	return d.startCompetition(ctx, compID, actor, true)
}

func (d *DB) startCompetition(ctx context.Context, compID string, actor int64, solo bool) (*Competition, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	c, err := getCompetitionCoreTx(ctx, tx, compID)
	if err != nil {
		return nil, err
	}
	if c.Owner != actor {
		return nil, ErrCompetitionForbidden
	}
	if c.State != CompetitionRegistration && c.State != CompetitionCreated {
		return nil, ErrCompetitionState
	}
	var members, owners, unready int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(CASE WHEN uid=? THEN 1 END),
		COUNT(CASE WHEN ready=0 THEN 1 END) FROM competition_member WHERE comp_id=?`, actor, compID).Scan(&members, &owners, &unready); err != nil {
		return nil, err
	}
	if owners != 1 || (solo && members != 1) || (members > 1 && unready > 0) {
		return nil, ErrCompetitionState
	}
	now := float64(time.Now().UnixNano()) / 1e9
	if _, err := tx.ExecContext(ctx, `UPDATE competition SET state=?, started_ts=? WHERE id=?`,
		CompetitionRunning, now, compID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return d.GetCompetition(ctx, compID)
}

// SettleCompetition 在写锁内确定参赛者、截止时间和有效渔获，定时任务与 6/3 竞争时仅首次提交发奖。
func (d *DB) SettleCompetition(ctx context.Context, id string, now float64, marker, wins string,
	score func(*Competition, map[int64][]CompetitionCatch) ([]CompetitionResult, error)) (bool, error) {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	c, err := getCompetitionCoreTx(ctx, tx, id)
	if err != nil {
		return false, err
	}
	end := c.StartedTS + float64(c.DurationSec)
	if c.State != CompetitionRunning || c.StartedTS <= 0 || c.DurationSec <= 0 || now < end {
		return false, nil
	}
	ids, err := competitionUIDsTx(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if len(ids) == 0 {
		return false, ErrCompetitionState
	}
	for _, uid := range ids {
		c.Members = append(c.Members, CompetitionMember{UID: uid})
	}
	catches, err := competitionCatches(ctx, tx, c, end)
	if err != nil {
		return false, err
	}
	results, err := score(c, catches)
	if err != nil {
		return false, err
	}
	if len(results) != len(ids) {
		return false, ErrCompetitionState
	}
	allowed := make(map[int64]bool, len(ids))
	for _, uid := range ids {
		allowed[uid] = true
	}
	for i := range results {
		r := &results[i]
		if !allowed[r.UID] || r.Rank != int64(i+1) || r.Score < 0 {
			return false, ErrCompetitionState
		}
		delete(allowed, r.UID)
		r.Prize = 0
		r.UpdatedTS = now
	}
	res, err := KVInsertMarkerTx(ctx, tx, marker)
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return false, ErrCompetitionState
	}
	if results[0].Score > 0 {
		r, err := termsFor(c)
		if err != nil {
			return false, err
		}
		var paid int64
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM competition_member WHERE comp_id=? AND paid_fee=? AND fee_currency=?`, id, r.Fee, r.Currency).Scan(&paid)
		if err != nil {
			return false, err
		}
		if r.Fee > 0 && paid != int64(len(ids)) {
			return false, ErrCompetitionFee
		}
		pool, err := competitionPool(r, int64(len(ids)))
		if err != nil {
			return false, err
		}
		winner := &results[0]
		winner.Prize = pool
		if err := competitionBalanceTx(ctx, tx, winner.UID, id, "competition_prize", r.Currency, pool); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO player_counters(uid,key,value) VALUES(?,?,1)
			ON CONFLICT(uid,key) DO UPDATE SET value=value+1`, winner.UID, wins); err != nil {
			return false, err
		}
	}
	if err := saveCompetitionResultsTx(ctx, tx, id, results); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE competition SET state=?,finished_ts=? WHERE id=?", CompetitionFinished, end, id); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func saveCompetitionResultsTx(ctx context.Context, tx *sql.Tx, compID string, rows []CompetitionResult) error {
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO competition_result(comp_id,uid,rank,score,weight_g,grade,updated_ts,prize,catches_json)
			VALUES(?,?,?,?,?,?,?,?,?)`,
			compID, r.UID, r.Rank, r.Score, r.WeightG, r.Grade, r.UpdatedTS, r.Prize, r.CatchesJSON); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) ListCompetitionResults(ctx context.Context, compID string) ([]CompetitionResult, error) {
	rows, err := d.SQL.QueryContext(ctx, `
		SELECT comp_id, uid, rank, score, weight_g, grade, updated_ts,prize,catches_json
		FROM competition_result WHERE comp_id=? ORDER BY rank, uid`, compID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CompetitionResult, 0)
	for rows.Next() {
		var r CompetitionResult
		if err := rows.Scan(&r.CompID, &r.UID, &r.Rank, &r.Score, &r.WeightG,
			&r.Grade, &r.UpdatedTS, &r.Prize, &r.CatchesJSON); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
