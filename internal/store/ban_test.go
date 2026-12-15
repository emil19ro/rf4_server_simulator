package store

import "testing"

func TestBanMigrationAndExpiry(t *testing.T) {
	db := openCatchHistoryDBAtVersion(t, 119)
	ctx := t.Context()
	if _, err := db.SQL.Exec(`INSERT INTO profile(uid,name,banned) VALUES(43,'old',1);
	CREATE TRIGGER fail_ban BEFORE INSERT ON schema_migrations WHEN NEW.version=120 BEGIN SELECT RAISE(ABORT,'test'); END;`); err != nil {
		t.Fatal(err)
	}
	instance := profileInstance(t, db, 43)
	if err := db.Migrate(); err == nil {
		t.Fatal("expected migration rollback")
	}
	assertCount(t, db, `SELECT COUNT(*) FROM pragma_table_info('profile') WHERE name IN ('ban_until','ban_reason')`, 0)
	if p, err := db.GetProfile(ctx, 43); err != nil || p.InstanceID != instance || !p.Banned || p.BanUntil != 0 || p.BanReason != "" {
		t.Fatalf("rollback lost legacy ban: %+v %v", p, err)
	}
	if _, err := db.SQL.Exec(`DROP TRIGGER fail_ban; ALTER TABLE profile ADD COLUMN ban_until INTEGER NOT NULL DEFAULT 0`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := db.Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := db.PlayerBan(ctx, 43); err != nil || b != (Ban{Active: true}) {
		t.Fatalf("legacy ban: %+v %v", b, err)
	}
	if _, err := db.SQL.Exec(`UPDATE profile SET ban_until=unixepoch(),ban_reason='old' WHERE uid=43`); err != nil {
		t.Fatal(err)
	}
	if b, err := db.IsBanned(ctx, 43); err != nil || b {
		t.Fatalf("expired: %v %v", b, err)
	}
	if p, err := db.GetProfile(ctx, 43); err != nil || p.InstanceID != instance || p.Banned || p.BanUntil != 0 || p.BanReason != "" {
		t.Fatalf("expired profile: %+v %v", p, err)
	}
	if list, err := db.TopPlayersByXP(ctx, 10); err != nil || len(list) != 1 || list[0].UID != 43 {
		t.Fatalf("expired ranking: %+v %v", list, err)
	}
}

func TestBanNoticeMigrationRollbackAndRetry(t *testing.T) {
	db := openCatchHistoryDBAtVersion(t, 120)
	if _, err := db.SQL.Exec(`CREATE TRIGGER fail_notice BEFORE INSERT ON schema_migrations WHEN NEW.version=121 BEGIN SELECT RAISE(ABORT,'test'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(); err == nil {
		t.Fatal("expected rollback")
	}
	assertCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name='ban_login_notice'`, 0)
	if _, err := db.SQL.Exec(`DROP TRIGGER fail_notice`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := db.Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	assertCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name='ban_login_notice'`, 1)
}

func TestBanMigrationFromPreviousBranchNumbers(t *testing.T) {
	// 旧版封禁分支在 117 后使用了主线后来分配给档案和账号的两个编号。
	db := openCatchHistoryDBAtVersion(t, 117)
	for _, name := range []string{"migrations/00120_profile_ban_details.sql", "migrations/00121_ban_login_notice.sql"} {
		body, err := migrationsFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, db, string(body))
	}
	mustExec(t, db, `INSERT INTO schema_migrations VALUES
		(118,'migrations/00118_profile_ban_details.sql',0),
		(119,'migrations/00119_ban_login_notice.sql',0);
		INSERT INTO profile(uid,name,banned,ban_until,ban_reason) VALUES(43,'old',1,unixepoch()+3600,'test');
		INSERT INTO ban_login_notice(digest,uid,expires) VALUES(zeroblob(32),43,unixepoch()+3600);`)
	for range 2 {
		if err := db.Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	p, err := db.GetProfile(t.Context(), 43)
	if err != nil || p.InstanceID == "" || !p.Banned || p.BanUntil == 0 || p.BanReason != "test" {
		t.Fatalf("upgraded profile: %+v %v", p, err)
	}
	assertCount(t, db, `SELECT COUNT(*) FROM ban_login_notice WHERE digest=zeroblob(32) AND uid=43 AND expires>unixepoch()`, 1)
	assertCount(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE version BETWEEN 118 AND 121`, 4)
}
