package gameserver

import (
	"testing"

	"rf4server/internal/proto"
	"rf4server/internal/store"
)

func TestCompetitionScoresAndEquipmentFilters(t *testing.T) {
	catches := []store.CompetitionCatch{
		{FishKey: "a", WeightG: 100}, {FishKey: "a", WeightG: 110}, {FishKey: "a", WeightG: 120},
		{FishKey: "b", WeightG: 320}, {FishKey: "c", WeightG: 90}, {FishKey: "d", WeightG: 10},
	}
	for i, want := range []int64{330, 320, 740, 3, 6, 4, 330, 750, 650, 100, 10} {
		if got := competitionScore(int64(i+1), catches); got != want {
			t.Errorf("胜负条件 %d 实得 %d 期望 %d", i+1, got, want)
		}
	}
	for _, cond := range []int64{10, 11} {
		rows := []competitionStanding{{UID: 1}, {UID: 2, Score: 180}, {UID: 3, Score: 55}}
		rankCompetition(cond, rows)
		if rows[0].UID != 3 || rows[2].UID != 1 {
			t.Fatalf("最轻单尾必须升序且空手排末位: %+v", rows)
		}
	}
	rules := competitionRules{FishKeys: []string{"a", "perch"}, RigClass: 5, RodType: 15, RigType: 52, RodPower: 4}
	valid := store.CompetitionCatch{FishKey: "perch", LocLevel: "sea", TackleCat: 11, RodType: 15, RigType: 52, RodPower: 4}
	if !rules.matches(valid, "sea") {
		t.Fatal("海钓类别未映射")
	}
	for _, change := range []func(*store.CompetitionCatch){
		func(r *store.CompetitionCatch) { r.FishKey = "b" }, func(r *store.CompetitionCatch) { r.LocLevel = "lake" },
		func(r *store.CompetitionCatch) { r.TackleCat = 2 }, func(r *store.CompetitionCatch) { r.RodType = 0 },
		func(r *store.CompetitionCatch) { r.RigType = 51 }, func(r *store.CompetitionCatch) { r.RodPower = 3 },
	} {
		bad := valid
		change(&bad)
		if rules.matches(bad, "sea") {
			t.Errorf("错误计入不匹配的渔获: %+v", bad)
		}
	}
}

func TestCompetitionSettlementSnapshotPrizeAndConfirmation(t *testing.T) {
	t.Parallel()
	env := newDLineTestEnv(t, 1)
	db, ctx := env.db, t.Context()
	for _, uid := range []int64{1, 2} {
		seedTravelTestPlayer(t, db, uid, 10000)
	}
	c := &store.Competition{ID: "snapshot", Owner: 1, MapKey: "lake", DurationSec: 60, CondJSON: `{"entry_fee":700,"fish_keys":["perch"],"rig_class":3,"rig_type":12,"rod_type":10,"rod_power":4,"win_cond":8}`}
	if err := db.CreateCompetition(ctx, c, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.JoinCompetition(ctx, c.ID, 2, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.SetCompetitionReady(ctx, c.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.StartCompetition(ctx, c.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`UPDATE competition SET started_ts=100 WHERE id='snapshot';
		INSERT INTO catch_log(uid,ts,source,fish_key,weight_g,grade,loc_level,tackle_cat,rod_type,rod_power,rig_type) VALUES
		(2,100,'catch','perch',55,2,'lake',3,10,4,12),(2,159.5,'keep','perch',182,2,'lake',3,10,4,12),
		(1,160,'keep','perch',900,2,'lake',3,10,4,12),(1,99,'keep','perch',900,2,'lake',3,10,4,12),
		(1,101,'keep','pike',900,2,'lake',3,10,4,12),(1,102,'keep','perch',999,2,'lake',3,10,3,12)`); err != nil {
		t.Fatal(err)
	}
	env.srv.settleDueCompetitions(nil, 159)
	if rows, err := db.ListCompetitionResults(ctx, c.ID); err != nil || len(rows) != 0 {
		t.Fatal("提前结算")
	}
	env.srv.settleDueCompetitions(nil, 165)
	env.srv.settleDueCompetitions(nil, 170)
	if _, err := db.SQL.Exec("DELETE FROM catch_log"); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []int64{1, 2} {
		env.sess.Userid = uid
		result := env.invoke(t, 6, 3, proto.Args524())
		list := result.Fields[0].Val
		if list.ArgCodeStr() != "8" || list.ArgCount() != 2 {
			t.Fatalf("成绩快照缺失: %+v", result)
		}
		first := list.ArgItem(0)
		if first.Fields[0].U32() != 1 || first.Fields[5].U32() != 2 || first.Fields[1].U32() != 1 || first.Fields[6].Byte() != 1 || first.Fields[2].U64() != 1190 {
			t.Fatalf("冠军、名次或奖金错误: %+v", first)
		}
		detail := first.Fields[4].Val
		fish := detail.Fields[0].Val
		if detail.Fields[1].U32() != 237 || fish.ArgCodeStr() != "9" || fish.ArgCount() != 2 ||
			fish.Items[0].Fields[4].U32() != proto.F32Bits(0.055) || fish.Items[1].Fields[4].U32() != proto.F32Bits(0.182) {
			t.Fatalf("渔获重量或汇总错误: %+v", detail)
		}
		last := list.ArgItem(1)
		if last.Fields[1].U32() != 0 || last.Fields[2].U64() != 0 || last.Fields[4].Val.Fields[0].Val.ArgCount() != 0 {
			t.Fatal("无有效渔获不应发奖")
		}
		env.invoke(t, 6, 8, proto.Args524())
		if got := env.invoke(t, 6, 2, nil); got.Kind != proto.KindNull {
			t.Fatal("确认后仍在比赛中")
		}
	}
	final, err := db.GetCompetition(ctx, c.ID)
	if err != nil || final.FinishedTS != 160 || len(final.Members) != 2 {
		t.Fatalf("截止时刻或名单漂移: %+v %v", final, err)
	}
	if got := travelTestSilver(t, db, 2); got != 10490 {
		t.Fatalf("奖金重复或漏发，余额 %d", got)
	}
	if got := env.srv.playerCounter(ctx, 2, careerCounterWins); got != 1 {
		t.Fatalf("冠军计数 %d", got)
	}
}

func TestCompetitionRodSnapshotFromOriginalGear(t *testing.T) {
	t.Parallel()
	srv, db, _ := newCatchLogHookSrv(t)
	ctx := t.Context()
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO item_def(numeric_id,item_id,category,attrs_json)
		VALUES(999994,'cup_rod',1,'{"fopbhlmkcpe":10,"ndpfblpkagj":4}');
		INSERT INTO item(guid,uid,item_id) VALUES('original',42,'cup_rod')`); err != nil {
		t.Fatal(err)
	}
	f := &RolledFish{FishGUID: newFishGUID(), GearGUID: "original", Species: "perch", WeightG: 182}
	if err := srv.insertCatchLogSettleTx(ctx, tx, 42, f, "lake", "lake", 1, "worm", 12, 1, 0, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM item WHERE guid='original'"); err != nil {
		t.Fatal(err)
	}
	if err := srv.insertCatchLogSettleTx(ctx, tx, 42, f, "lake", "lake", 1, "worm", 6, 1, 0, 101); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM catch_log WHERE uid=42 AND rod_type=10 AND rod_power=4 AND rig_type=12 AND tackle_cat=3`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("原竿快照未锁定: %d %v", n, err)
	}
}
