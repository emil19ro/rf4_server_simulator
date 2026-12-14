package store

import (
	"path/filepath"
	"testing"
)

func TestFishPaintSeedMigrationCounts(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fish-paint-seed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	for range 2 {
		if err := db.Migrate(); err != nil {
			t.Fatal(err)
		}
	}

	assertCount(t, db, `SELECT COUNT(*) FROM fish_paint`, 611)
	assertCount(t, db, `SELECT COUNT(*) FROM fish_paint WHERE zone_fixed_points_json <> '[]'`, 501)
	assertCount(t, db, `SELECT COUNT(*) FROM fish_paint WHERE zone_depth_bands_json <> '[]'`, 611)
	assertCount(t, db, `SELECT COUNT(*) FROM fish_paint WHERE mode NOT IN ('global','area')`, 0)
}
