package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func cafeBountyTestSlots(reward int64) []CafeBountySlot {
	out := make([]CafeBountySlot, 0, CafeBountySlotCount)
	for i := 0; i < CafeBountySlotCount; i++ {
		out = append(out, CafeBountySlot{
			Slot:          i,
			Species:       "bream",
			MinWeightG:    int64(100 + i*10),
			Quantity:      int64(1 + i%3),
			RewardCents:   reward + int64(i),
			PeriodSeconds: int64(3600 + i*60),
		})
	}
	return out
}

func TestCafeBountySaveVersionAndReset(t *testing.T) {
	db := openIntegrityTestDB(t)
	ctx := context.Background()
	if _, err := db.SaveCafeBountyWater(ctx, " level_001_lake ", cafeBountyTestSlots(1000), "admin"); err != nil {
		t.Fatal(err)
	}
	slots, version, refreshedAt, err := db.GetCafeBountyWater(ctx, "level_001_lake")
	if err != nil || version != 1 || refreshedAt != 0 || len(slots) != CafeBountySlotCount {
		t.Fatalf("首次读取错误: version=%d slots=%d err=%v", version, len(slots), err)
	}
	if slots[3].MinWeightG != 130 || slots[3].RewardCents != 1003 || slots[3].PeriodSeconds != 3780 {
		t.Fatalf("槽位内容不一致: %+v", slots[3])
	}
	waters, err := db.ListCafeBountyWaters(ctx)
	if err != nil || len(waters) != 1 || waters[0].Version != 1 || waters[0].UpdatedBy != "admin" {
		t.Fatalf("覆盖列表错误: %+v %v", waters, err)
	}

	// 内容完全相同再保存一次不应递增版本，避免重复点保存重置当前一轮订单。
	if v, err := db.SaveCafeBountyWater(ctx, "level_001_lake", cafeBountyTestSlots(1000), "admin"); err != nil || v != 1 {
		t.Fatalf("相同配置不应递增版本: version=%d err=%v", v, err)
	}

	if _, err := db.SaveCafeBountyWater(ctx, "level_001_lake", cafeBountyTestSlots(2000), "ops"); err != nil {
		t.Fatal(err)
	}
	slots, version, _, err = db.GetCafeBountyWater(ctx, "level_001_lake")
	if err != nil || version != 2 || len(slots) != CafeBountySlotCount || slots[0].RewardCents != 2000 {
		t.Fatalf("二次保存未替换槽位: version=%d %+v %v", version, slots, err)
	}
	assertCount(t, db, `SELECT COUNT(*) FROM cafe_bounty_slot WHERE level_key='level_001_lake'`, CafeBountySlotCount)

	removed, err := db.ResetCafeBountyWater(ctx, "level_001_lake")
	if err != nil || !removed {
		t.Fatalf("重置失败: %v %v", removed, err)
	}
	slots, version, refreshedAt, err = db.GetCafeBountyWater(ctx, "level_001_lake")
	if err != nil || version != 0 || refreshedAt != 0 || len(slots) != 0 {
		t.Fatalf("重置后仍有覆盖: %+v %d %v", slots, version, err)
	}
	assertCount(t, db, `SELECT COUNT(*) FROM cafe_bounty_slot`, 0)
	if removed, err := db.ResetCafeBountyWater(ctx, "level_001_lake"); err != nil || removed {
		t.Fatalf("二次重置应返回 false: %v %v", removed, err)
	}
}

func TestCafeBountyRefreshBumpsVersionAndAnchors(t *testing.T) {
	db := openIntegrityTestDB(t)
	ctx := context.Background()
	if _, err := db.SaveCafeBountyWater(ctx, "level_001_lake", cafeBountyTestSlots(1000), "admin"); err != nil {
		t.Fatal(err)
	}
	before := time.Now().Unix()
	version, refreshedAt, err := db.RefreshCafeBountyWater(ctx, "level_001_lake", "admin")
	if err != nil || version != 2 || refreshedAt < before {
		t.Fatalf("立即刷单失败: version=%d refreshedAt=%d err=%v", version, refreshedAt, err)
	}
	slots, gotVersion, gotAnchor, err := db.GetCafeBountyWater(ctx, "level_001_lake")
	if err != nil || gotVersion != version || gotAnchor != refreshedAt || len(slots) != CafeBountySlotCount {
		t.Fatalf("刷单后读取不一致: version=%d anchor=%d slots=%d err=%v", gotVersion, gotAnchor, len(slots), err)
	}
	if slots[0].RewardCents != 1000 {
		t.Fatalf("刷单不应改动配置: %+v", slots[0])
	}
	if _, _, err := db.RefreshCafeBountyWater(ctx, "level_999_missing", "admin"); err != nil {
		t.Fatalf("内置水域也应能立即刷单: %v", err)
	}
	anchor, err := db.GetCafeBountyAnchor(ctx, "level_999_missing")
	if err != nil || anchor <= 0 {
		t.Fatalf("内置水域刷单未写锚点: anchor=%d err=%v", anchor, err)
	}
	if _, _, _, err := db.GetCafeBountyWater(ctx, "level_999_missing"); err != nil {
		t.Fatalf("内置水域读覆盖不应报错: %v", err)
	}
	if _, err := db.ResetCafeBountyWater(ctx, "level_001_lake"); err != nil {
		t.Fatal(err)
	}
	assertCount(t, db, `SELECT COUNT(*) FROM cafe_bounty_refresh`, 1)
	if _, err := db.ResetCafeBountyWater(ctx, "level_999_missing"); err != nil {
		t.Fatal(err)
	}
	assertCount(t, db, `SELECT COUNT(*) FROM cafe_bounty_refresh`, 0)
	if anchor, err := db.GetCafeBountyAnchor(ctx, "level_999_missing"); err != nil || anchor != 0 {
		t.Fatalf("重置后锚点未清除: anchor=%d err=%v", anchor, err)
	}
}

func TestCafeBountySaveRejectsInvalidSlots(t *testing.T) {
	db := openIntegrityTestDB(t)
	ctx := context.Background()
	base := cafeBountyTestSlots(1000)
	tests := map[string][]CafeBountySlot{
		"槽位不足": func() []CafeBountySlot { return base[:9] }(),
		"重复槽位": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[1].Slot = 0
			return rows
		}(),
		"空鱼种": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[2].Species = " "
			return rows
		}(),
		"条数为零": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[3].Quantity = 0
			return rows
		}(),
		"周期过短": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[4].PeriodSeconds = 59
			return rows
		}(),
		"悬赏为零": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[5].RewardCents = 0
			return rows
		}(),
		"重量超上限": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[6].MinWeightG = CafeBountyMaxWeightG + 1
			return rows
		}(),
		"悬赏超上限": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[7].RewardCents = CafeBountyMaxRewardCents + 1
			return rows
		}(),
		"条数超上限": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[8].Quantity = CafeBountyMaxQuantity + 1
			return rows
		}(),
		"周期超上限": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[9].PeriodSeconds = CafeBountyMaxPeriodSeconds + 1
			return rows
		}(),
		"鱼种过长": func() []CafeBountySlot {
			rows := cafeBountyTestSlots(1000)
			rows[2].Species = strings.Repeat("a", 65)
			return rows
		}(),
	}
	for name, slots := range tests {
		if _, err := db.SaveCafeBountyWater(ctx, "level_001_lake", slots, "admin"); !errors.Is(err, ErrCafeBountyInvalid) {
			t.Fatalf("%s: 期望 ErrCafeBountyInvalid，实得 %v", name, err)
		}
	}
	assertCount(t, db, `SELECT COUNT(*) FROM cafe_bounty_water`, 0)
	assertCount(t, db, `SELECT COUNT(*) FROM cafe_bounty_slot`, 0)
}

func TestCafeWatersAndRoster(t *testing.T) {
	db := openIntegrityTestDB(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO loc_alias(alias,loc) VALUES('level_900_test','测试湖')`,
		`INSERT INTO loc_wiki_fish(loc,fish_key,fish_zh) VALUES('测试湖','bream','欧鳊'),('测试湖','roach','拟鲤')`,
		`INSERT INTO loc_fish(loc,fish_key,name_zh,catches) VALUES('测试湖','bream','欧鳊',20),('测试湖','roach','拟鲤',10)`,
		`INSERT INTO species_weight(fish_key,min_g,max_g) VALUES('bream',200,5000),('roach',30,1500)`,
	} {
		if _, err := db.SQL.Exec(q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	waters, err := db.CafeWaters(ctx)
	if err != nil || len(waters) != 1 || waters[0].Level != "level_900_test" || waters[0].Name != "测试湖" {
		t.Fatalf("水域列表错误: %+v %v", waters, err)
	}
	roster, err := db.CafeRoster(ctx, "level_900_test")
	if err != nil || len(roster) != 2 {
		t.Fatalf("名册错误: %+v %v", roster, err)
	}
	if roster[0].FishKey != "bream" || roster[0].NameZh != "欧鳊" || roster[0].MaxG != 5000 || roster[1].MinG != 30 {
		t.Fatalf("名册内容错误: %+v", roster)
	}
}
