package store

import (
	"errors"
	"testing"
	"time"
)

func TestCompetitionMigrationRollbackAndUpgrade(t *testing.T) {
	t.Parallel()
	db := openCatchHistoryDBAtVersion(t, 135)
	if _, err := db.SQL.Exec(`INSERT INTO competition(id,owner,state) VALUES('old',1,1);
		INSERT INTO competition_member(comp_id,uid) VALUES('old',1);
		INSERT INTO catch_log(uid,ts,source,weight_g,fish_key) VALUES(1,123,'keep',500,'perch');
		CREATE TRIGGER fail_competition_upgrade BEFORE INSERT ON schema_migrations WHEN NEW.version=136
		BEGIN SELECT RAISE(ABORT,'migration failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(); err == nil {
		t.Fatal("迁移登记失败应回滚")
	}
	assertCount(t, db, `SELECT COUNT(*) FROM pragma_table_info('competition_member') WHERE name='paid_fee'`, 0)
	assertCount(t, db, `SELECT COUNT(*) FROM pragma_table_info('catch_log') WHERE name='rod_power'`, 0)
	assertCount(t, db, `SELECT COUNT(*) FROM competition_member WHERE uid=1`, 1)
	if _, err := db.SQL.Exec("DROP TRIGGER fail_competition_upgrade"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := db.Migrate(); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SQL.Exec("DELETE FROM schema_migrations WHERE version=136"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Migrate(); err != nil {
		t.Fatal(err)
	}
	assertCount(t, db, `SELECT COUNT(*) FROM competition_member WHERE uid=1 AND confirmed=0 AND paid_fee=0`, 1)
	assertCount(t, db, `SELECT COUNT(*) FROM catch_log WHERE weight_g=500 AND rod_type=0 AND rod_power=0 AND rig_type=0`, 1)
	assertCount(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version=136`, 1)
}

func TestCompetitionFeesAndQuota(t *testing.T) {
	t.Parallel()
	db := openSocialTestDB(t)
	ctx := t.Context()
	for _, uid := range []int64{1, 2} {
		if _, err := db.EnsureProfile(ctx, uid); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.SQL.Exec("UPDATE profile SET silver=50000,gold=2000,level=10"); err != nil {
		t.Fatal(err)
	}
	c := &Competition{ID: "fee", Owner: 1, CondJSON: `{"entry_fee":5001}`}
	if err := db.CreateCompetition(ctx, c, true); !errors.Is(err, ErrCompetitionFee) {
		t.Fatalf("超过普通额度: %v", err)
	}
	assertCount(t, db, "SELECT COUNT(*) FROM competition", 0)
	if _, err := db.SQL.Exec("UPDATE profile SET membership=2 WHERE uid=1"); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCompetition(ctx, c, true); err != nil {
		t.Fatal(err)
	}
	if left, err := db.CompetitionFeeRemaining(ctx, 1); err != nil || left != 24999 {
		t.Fatalf("会员剩余额度 %d %v", left, err)
	}
	if _, _, err := db.JoinCompetition(ctx, c.ID, 2, 0); !errors.Is(err, ErrCompetitionFee) {
		t.Fatalf("不应绕过限额: %v", err)
	}
	assertCount(t, db, "SELECT COUNT(*) FROM competition_member", 1)
	newTerms := `{"entry_fee":60000}`
	if _, err := db.UpdateCompetition(ctx, c.ID, 1, CompetitionPatch{CondJSON: &newTerms}); !errors.Is(err, ErrCompetitionFee) {
		t.Fatalf("改费失败应回滚: %v", err)
	}
	assertCount(t, db, "SELECT COUNT(*) FROM profile WHERE uid=1 AND silver=44999", 1)
	if _, err := db.LeaveCompetition(ctx, c.ID, 1); err != nil {
		t.Fatal(err)
	}
	if left, err := db.CompetitionFeeRemaining(ctx, 1); err != nil || left != 30000 {
		t.Fatalf("退款后额度 %d %v", left, err)
	}
	before := time.Date(2026, 12, 2, 7, 59, 59, 0, time.Local)
	if competitionDay(before) != "2026-12-01" || competitionDay(before.Add(time.Second)) != "2026-12-02" {
		t.Fatal("限额日应在 08:00 切换")
	}
	c = &Competition{ID: "gold", Owner: 1, CondJSON: `{"entry_fee":700,"currency":1,"region":"CN","min_level":10}`}
	if err := db.CreateCompetition(ctx, c, true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec("UPDATE profile SET level=9 WHERE uid=2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.JoinCompetition(ctx, c.ID, 2, 0); !errors.Is(err, ErrCompetitionEligibility) {
		t.Fatalf("不应绕过等级: %v", err)
	}
	if _, err := db.SQL.Exec("UPDATE profile SET level=10,region='RU' WHERE uid=2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.JoinCompetition(ctx, c.ID, 2, 0); !errors.Is(err, ErrCompetitionEligibility) {
		t.Fatalf("不应跨区报名金币赛: %v", err)
	}
	if _, err := db.SQL.Exec("UPDATE profile SET region='CN' WHERE uid=2"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		room, joined, err := db.JoinCompetition(ctx, c.ID, 2, 0)
		if err != nil || joined != (i == 0) || CompetitionPrizePool(room) != 1400 {
			t.Fatalf("金币参赛 %v %v", room, err)
		}
	}
	if left, err := db.CompetitionFeeRemaining(ctx, 2); err != nil || left != 5000 {
		t.Fatalf("金币赛消耗银币额度 %d %v", left, err)
	}
	assertCount(t, db, "SELECT COUNT(*) FROM profile WHERE uid IN (1,2) AND gold=1300 AND silver=50000", 2)
	newTerms = `{"entry_fee":800,"currency":1,"region":"CN"}`
	if _, err := db.UpdateCompetition(ctx, c.ID, 1, CompetitionPatch{CondJSON: &newTerms}); !errors.Is(err, ErrCompetitionFee) {
		t.Fatalf("不能代替已报名玩家同意改费: %v", err)
	}
	for range 2 {
		if _, err := db.KickCompetitionMember(ctx, c.ID, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	assertCount(t, db, "SELECT COUNT(*) FROM profile WHERE uid=2 AND gold=2000", 1)
	assertCount(t, db, "SELECT COUNT(*) FROM txn WHERE uid=2 AND kind='competition_refund'", 1)
}
