package store

import (
	"context"
	"errors"
	"testing"
)

func TestCompetitionLifecycleAndPermissions(t *testing.T) {
	db := openSocialTestDB(t)
	ctx := context.Background()
	comp := &Competition{
		ID: "comp-1", Name: "Cup", State: CompetitionCreated, Owner: 1,
		MaxMembers: 4, CondJSON: `{"win_cond":2}`, DurationSec: 3600,
	}
	if err := db.CreateCompetition(ctx, comp, true); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetCompetition(ctx, comp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != CompetitionRegistration || len(got.Members) != 1 {
		t.Fatalf("created=%+v", got)
	}
	if _, joined, err := db.JoinCompetition(ctx, comp.ID, 2, 0); err != nil || !joined {
		t.Fatalf("join: joined=%v err=%v", joined, err)
	}
	if _, joined, err := db.JoinCompetition(ctx, comp.ID, 2, 0); err != nil || joined {
		t.Fatalf("repeat join: joined=%v err=%v", joined, err)
	}
	if _, changed, err := db.SetCompetitionReady(ctx, comp.ID, 2, true); err != nil || !changed {
		t.Fatalf("ready: changed=%v err=%v", changed, err)
	}
	if _, changed, err := db.SetCompetitionReady(ctx, comp.ID, 2, true); err != nil || changed {
		t.Fatalf("repeat ready: changed=%v err=%v", changed, err)
	}
	renamed := "Renamed"
	if _, err := db.UpdateCompetition(ctx, comp.ID, 2, CompetitionPatch{Name: &renamed}); !errors.Is(err, ErrCompetitionForbidden) {
		t.Fatalf("non-owner update err=%v", err)
	}
	if updated, err := db.UpdateCompetition(ctx, comp.ID, 1, CompetitionPatch{Name: &renamed}); err != nil || updated.Name != renamed {
		t.Fatalf("owner update=%+v err=%v", updated, err)
	}
	if _, err := db.StartCompetition(ctx, comp.ID, 2); !errors.Is(err, ErrCompetitionForbidden) {
		t.Fatalf("non-owner start err=%v", err)
	}
	if _, err := db.KickCompetitionMember(ctx, comp.ID, 2, 1); !errors.Is(err, ErrCompetitionForbidden) {
		t.Fatalf("non-owner kick err=%v", err)
	}
	kicked, err := db.KickCompetitionMember(ctx, comp.ID, 1, 2)
	if err != nil || len(kicked.Members) != 1 {
		t.Fatalf("kick=%+v err=%v", kicked, err)
	}
	if _, joined, err := db.JoinCompetition(ctx, comp.ID, 2, 0); err != nil || !joined {
		t.Fatalf("rejoin: joined=%v err=%v", joined, err)
	}
	if _, err := db.StartCompetition(ctx, comp.ID, 1); !errors.Is(err, ErrCompetitionState) {
		t.Fatalf("未准备不应开赛: %v", err)
	}
	if ready, _, err := db.SetCompetitionReady(ctx, comp.ID, 2, true); err != nil || ready.State != CompetitionCreated {
		t.Fatalf("全员准备: %+v %v", ready, err)
	}
	started, err := db.StartCompetition(ctx, comp.ID, 1)
	if err != nil || started.State != CompetitionRunning || started.StartedTS <= 0 {
		t.Fatalf("started=%+v err=%v", started, err)
	}
}

func TestCompetitionReadyRepairsLegacyState(t *testing.T) {
	db := openSocialTestDB(t)
	ctx := context.Background()
	comp := &Competition{
		ID: "comp-stale-ready", Name: "Cup", State: CompetitionCreated, Owner: 1,
		MaxMembers: 4, CondJSON: `{"win_cond":2}`, DurationSec: 3600,
	}
	if err := db.CreateCompetition(ctx, comp, true); err != nil {
		t.Fatal(err)
	}
	if _, joined, err := db.JoinCompetition(ctx, comp.ID, 2, 0); err != nil || !joined {
		t.Fatalf("join: joined=%v err=%v", joined, err)
	}
	if _, err := db.SQL.Exec(`UPDATE competition_member SET ready=1 WHERE comp_id=?`, comp.ID); err != nil {
		t.Fatal(err)
	}
	got, changed, err := db.SetCompetitionReady(ctx, comp.ID, 2, true)
	if err != nil || !changed || got.State != CompetitionCreated {
		t.Fatalf("全员已准备但状态残留报名态: state=%v changed=%v err=%v", got, changed, err)
	}
	if got, changed, err := db.SetCompetitionReady(ctx, comp.ID, 2, true); err != nil || changed || got.State != CompetitionCreated {
		t.Fatalf("状态一致时重复准备应保持幂等: state=%v changed=%v err=%v", got, changed, err)
	}
	if _, err := db.SQL.Exec(`UPDATE competition_member SET ready=0 WHERE comp_id=? AND uid=1`, comp.ID); err != nil {
		t.Fatal(err)
	}
	got, changed, err = db.SetCompetitionReady(ctx, comp.ID, 1, false)
	if err != nil || !changed || got.State != CompetitionRegistration {
		t.Fatalf("有人未准备但状态残留待开始: state=%v changed=%v err=%v", got, changed, err)
	}
}

func TestCompetitionOwnerCancelsRoom(t *testing.T) {
	db := openSocialTestDB(t)
	ctx := context.Background()
	comp := &Competition{
		ID: "comp-2", Name: "Cup", State: CompetitionCreated, Owner: 10,
		MaxMembers: 4, CondJSON: `{"win_cond":8}`, DurationSec: 3600,
	}
	if err := db.CreateCompetition(ctx, comp, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.JoinCompetition(ctx, comp.ID, 20, 0); err != nil {
		t.Fatal(err)
	}
	afterLeave, err := db.LeaveCompetition(ctx, comp.ID, 10)
	if err != nil || afterLeave.State != CompetitionAborted || len(afterLeave.RemovedUIDs) != 2 {
		t.Fatalf("房主取消未解散: %+v %v", afterLeave, err)
	}
	if _, err := db.GetCompetition(ctx, comp.ID); !errors.Is(err, ErrCompetitionNotFound) {
		t.Fatalf("仍有已取消的房间: %v", err)
	}
	if current, err := db.CompetitionForUser(ctx, 20); err != nil || current != nil {
		t.Fatalf("仍有报名: %+v %v", current, err)
	}
}
