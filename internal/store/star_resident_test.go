package store

import (
	"errors"
	"testing"
)

func TestStarResidentUpgradeRollbackAndRetry(t *testing.T) {
	db := openCatchHistoryDBAtVersion(t, 135)
	ctx := t.Context()
	mustExec(t, db, `INSERT INTO named_fish(fish_id,species,name,place,weight_g,length_m,grade,catches) VALUES('old','perch','Old','loc16_31',11200,1.04,4,1);
 INSERT INTO catch_log(ts,source,uid,catch_guid,weight_g,length_m,bait) VALUES
 (100.9,'catch',91,'old',10000,1,'worm'),(100.9,'keep',91,'old',10000,1,'worm'),
 (110,'catch',92,'old',11200,1.04,'fly'),(120,'admin_record_restore',93,'old',90000,2,'fake');
 CREATE TRIGGER fail_resident_migration BEFORE INSERT ON schema_migrations WHEN NEW.version=137
 BEGIN SELECT RAISE(ABORT,'reject'); END`)
	if err := db.Migrate(); err == nil {
		t.Fatal("登记失败应回滚迁移")
	}
	assertCount(t, db, `SELECT COUNT(*) FROM named_fish WHERE fish_id='old'`, 1)
	assertCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name='star_resident'`, 0)
	mustExec(t, db, "DROP TRIGGER fail_resident_migration")
	for range 2 {
		if err := db.Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	assertCount(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name='named_fish'`, 0)
	list, err := db.StarResidentList(ctx, "level_016_yama")
	if err != nil || len(list) != 1 {
		t.Fatalf("旧水域榜单=%v err=%v", list, err)
	}
	r := list[0]
	if r.UID != 91 || r.Catches != 2 || r.LastCatchAt != 110 || r.WeightG != 11200 || r.State != StarResidentInPool {
		t.Fatalf("迁移后居民=%+v", r)
	}
	history, err := db.StarResidentHistoryList(ctx, r.FishID)
	if err != nil || len(history) != 2 || history[0].CaughtAt != 100 || history[0].WeightG != 10000 || history[1].UID != 92 || history[1].Bait != "fly" {
		t.Fatalf("迁移后历史=%+v err=%v", history, err)
	}
	for _, tc := range []struct {
		place, species string
		want           int
	}{
		{"level_016_yama", "perch", 1}, {"level_017_other", "perch", 0}, {"loc16_32", "perch", 0}, {"level_016_yama", "pike", 0},
	} {
		got, err := db.StarResidentCandidates(ctx, tc.place, tc.species)
		if err != nil || len(got) != tc.want {
			t.Fatalf("候选 %+v = %v err=%v", tc, got, err)
		}
	}
}

func TestStarResidentKeepAtomic(t *testing.T) {
	db := openIntegrityTestDB(t)
	ctx := t.Context()
	r := &StarResident{FishID: "original", Species: "perch", Name: "One", WeightG: 10000, LengthM: 1, Grade: 4}
	if err := db.StarResidentInsert(ctx, r, nil); err != nil {
		t.Fatal(err)
	}
	e := &KeepnetEntry{UID: 85, EchoGUID: "later", StarResidentID: r.FishID, WeightG: 10000, LengthM: 1, Species: "perch", Cat: 4, TS: 150}
	if _, err := db.KeepFishingCatchWithCapacity(ctx, e, 100, 0, 0); !errors.Is(err, ErrKeepnetFull) {
		t.Fatalf("护网满 err=%v", err)
	}
	mustExec(t, db, `CREATE TRIGGER fail_resident_history BEFORE INSERT ON star_resident_catch BEGIN SELECT RAISE(ABORT,'reject'); END`)
	if _, err := db.KeepFishingCatchWithCapacity(ctx, e, 100, 0, 1); err == nil {
		t.Fatal("入护历史失败应回滚")
	}
	assertCount(t, db, "SELECT COUNT(*) FROM star_resident WHERE state=1", 1)
	assertCount(t, db, "SELECT COUNT(*) FROM keepnet_items", 0)
	mustExec(t, db, "DROP TRIGGER fail_resident_history")
	for range 2 {
		if kept, err := db.KeepFishingCatchWithCapacity(ctx, e, 100, 0, 1); err != nil || !kept {
			t.Fatalf("入护=%v err=%v", kept, err)
		}
	}
	late := *e
	late.UID, late.EchoGUID = 86, "overlap"
	if kept, err := db.KeepFishingCatchWithCapacity(ctx, &late, 100, 0, 1); err != nil || kept {
		t.Fatalf("迟到的入护应消费残留状态，kept=%v err=%v", kept, err)
	}
	assertCount(t, db, "SELECT COUNT(*) FROM star_resident WHERE state=0", 1)
	assertCount(t, db, "SELECT COUNT(*) FROM star_resident_catch", 1)
	assertCount(t, db, "SELECT COUNT(*) FROM keepnet_items", 1)
}
