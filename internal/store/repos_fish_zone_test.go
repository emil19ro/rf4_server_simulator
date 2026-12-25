package store

import (
	"errors"
	"strconv"
	"testing"
)

func validTestFishZone(name string, fish ...FishZoneFish) FishZone {
	return FishZone{
		Loc:        "lake",
		Name:       name,
		Kind:       "grid_rect",
		GX1:        1,
		GZ1:        1,
		Mode:       "exclusive",
		Boost:      1,
		KeepOthers: 1,
		Enabled:    true,
		Fish:       fish,
	}
}

// 后台拿着已被删除的区域 ID 保存时，必须显式拒绝并回滚，
// 不能静默成功后留下 ListFishZones 永远看不见的孤儿名册行。
func TestSaveFishZoneRejectsStaleID(t *testing.T) {
	db := openMigratedTestDB(t)
	ctx := t.Context()
	z := validTestFishZone("old", FishZoneFish{FishKey: "carp", Weight: 1, Enabled: true})
	if err := db.SaveFishZone(ctx, &z, "admin"); err != nil {
		t.Fatal(err)
	}
	if z.ID <= 0 {
		t.Fatalf("expected new zone ID, got %d", z.ID)
	}
	staleID := z.ID
	if err := db.DeleteFishZone(ctx, staleID); err != nil {
		t.Fatal(err)
	}

	stale := validTestFishZone("ghost", FishZoneFish{FishKey: "carp", Weight: 1, Enabled: true})
	stale.ID = staleID
	err := db.SaveFishZone(ctx, &stale, "admin")
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("saving a deleted zone should return *ValidationError, got %v", err)
	}
	if verr.Code != "zone_id" {
		t.Fatalf("expected validation code zone_id, got %q", verr.Code)
	}
	idSQL := strconv.FormatInt(staleID, 10)
	assertCount(t, db, `SELECT COUNT(*) FROM fish_zone WHERE id=`+idSQL, 0)
	assertCount(t, db, `SELECT COUNT(*) FROM fish_zone_fish WHERE zone_id=`+idSQL, 0)
}

// 正常路径不受影响：对现存区域保存后，改名与名册数量都要生效。
func TestSaveFishZoneUpdatesExistingZone(t *testing.T) {
	db := openMigratedTestDB(t)
	ctx := t.Context()
	z := validTestFishZone("before", FishZoneFish{FishKey: "carp", Weight: 1, Enabled: true})
	if err := db.SaveFishZone(ctx, &z, "admin"); err != nil {
		t.Fatal(err)
	}
	id := z.ID
	idSQL := strconv.FormatInt(id, 10)

	z.Name = "after"
	z.Fish = []FishZoneFish{
		{FishKey: "carp", Weight: 2, Enabled: true},
		{FishKey: "perch", Weight: 1, Enabled: true},
	}
	if err := db.SaveFishZone(ctx, &z, "admin"); err != nil {
		t.Fatalf("updating an existing zone should succeed: %v", err)
	}

	assertCount(t, db, `SELECT COUNT(*) FROM fish_zone WHERE id=`+idSQL, 1)
	assertCount(t, db, `SELECT COUNT(*) FROM fish_zone_fish WHERE zone_id=`+idSQL, 2)
	zones, err := db.ListFishZones(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got *FishZone
	for i := range zones {
		if zones[i].ID == id {
			got = &zones[i]
		}
	}
	if got == nil {
		t.Fatalf("zone %d missing from ListFishZones", id)
	}
	if got.Name != "after" {
		t.Fatalf("name not updated: %q", got.Name)
	}
	if len(got.Fish) != 2 {
		t.Fatalf("expected 2 roster rows, got %d: %+v", len(got.Fish), got.Fish)
	}
	for _, f := range got.Fish {
		if f.FishKey == "carp" && f.Weight != 2 {
			t.Fatalf("carp weight not updated: %+v", f)
		}
	}
}
