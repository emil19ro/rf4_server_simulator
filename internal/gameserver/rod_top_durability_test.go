package gameserver

// 竿受力磨损必须同步推进顶层 item.durability 列。
// 钓组页读 wire 树里的嵌套子件（竿坯/导环）耐久，能看到损耗；而工坊 21/1、
// 组件分析页读 item.durability 顶层列。旧实现 applyRodStressWear 只把磨损写进
// fields_json、把 row.Durability 原值传回，导致这两个页面恒显示 0% 损耗。
// 本测试钉住顶层列随零件下降，回滚修复即变红。

import (
	"context"
	"math"
	"testing"

	"rf4server/internal/store"
)

func TestRodStressWearLowersTopDurability(t *testing.T) {
	srv, db := newRigTestServer(t)
	ctx := context.Background()
	rod, err := srv.CreateItem(ctx, wearTestUID, "feeder_10125_FD360", "backpack", 1)
	if err != nil {
		t.Fatalf("造竿失败: %v", err)
	}
	before := wearReelRow(t, db, ctx, rod.GUID).Durability
	if before <= 0 {
		t.Fatalf("竿初始耐久应大于 0，实得 %v", before)
	}

	// 给足受力秒，触发竿坯/导环磨损（不需要轮子，竿侧路径独立落库）。
	counts := reelPartCounts{StressSecs: 600}
	parts := srv.applyRodStressWear(ctx, wearTestUID, rod.GUID, counts)
	if len(parts) == 0 {
		t.Fatal("受力磨损应磨到竿坯/导环")
	}

	row := wearReelRow(t, db, ctx, rod.GUID)
	if !(row.Durability < before) {
		t.Fatalf("顶层耐久必须随零件下降：%.6f -> %.6f", before, row.Durability)
	}

	// 导环消耗更快，不能覆盖竿坯的耐久。
	fields, err := FieldsFromJSON(row.FieldsJSON)
	if err != nil {
		t.Fatalf("解析竿字段树失败: %v", err)
	}
	blank, _ := snapshotPart(t, srv, fields, reelPartCatRodBlank)
	guide, _ := snapshotPart(t, srv, fields, reelPartCatGuides)
	life := reelChildDurability(blank)
	if !(reelChildDurability(guide) < life && life < before) {
		t.Fatal("测试需要导环和竿坯均已磨损、且导环磨损更多")
	}
	if got := snapshotFloat(fields, row.WireClass, csDurability); row.Durability != life || got != life {
		t.Fatalf("整竿列 %.8f 字段 %.8f，竿坯 %.8f 导环 %.8f", row.Durability, got, life, reelChildDurability(guide))
	}
}

func TestRodStressWearPersistsPartsWhenTopIsAlreadyLower(t *testing.T) {
	srv, db := newRigTestServer(t)
	ctx := t.Context()
	rod, err := srv.CreateItem(ctx, wearTestUID, "feeder_10125_FD360", "backpack", 1)
	if err != nil {
		t.Fatalf("造竿失败: %v", err)
	}
	fields := snapshotFields(t, rod.FieldsJSON)
	blank, _ := snapshotPart(t, srv, fields, reelPartCatRodBlank)
	guide, _ := snapshotPart(t, srv, fields, reelPartCatGuides)
	if !setWireFloat(fields, rod.WireClass, fieldIdxByCS(rod.WireClass, csDurability), .5) {
		t.Fatal("设置顶层耐久失败")
	}
	if err := db.UpdateItemFields(ctx, rod.GUID, snapshotJSON(t, fields), rod.Qty, .5, rod.Workmanship, rod.RigGUID); err != nil {
		t.Fatalf("预置鱼竿状态失败: %v", err)
	}

	blankCreatedIdx := fieldIdxByCS(blank.Class, csCreated)
	guideCreatedIdx := fieldIdxByCS(guide.Class, csCreated)
	blankCreatedBefore := u64Of(blank.Fields[blankCreatedIdx].Num)
	guideCreatedBefore := u64Of(guide.Fields[guideCreatedIdx].Num)
	parts := srv.applyRodStressWear(ctx, wearTestUID, rod.GUID, reelPartCounts{StressSecs: 600})
	if len(parts) == 0 {
		t.Fatal("受力磨损应命中竿坯或导环")
	}

	after := mustItem(t, db, rod.GUID)
	if after.Durability != .5 {
		t.Fatalf("顶层耐久低于竿坯时不应被抬高，实得 %v", after.Durability)
	}
	afterFields := snapshotFields(t, after.FieldsJSON)
	afterBlank, _ := snapshotPart(t, srv, afterFields, reelPartCatRodBlank)
	afterGuide, _ := snapshotPart(t, srv, afterFields, reelPartCatGuides)
	if reelChildDurability(afterBlank) >= 1 || reelChildDurability(afterGuide) >= 1 {
		t.Fatalf("子件受力磨损没有持久化，竿坯=%v 导环=%v", reelChildDurability(afterBlank), reelChildDurability(afterGuide))
	}
	if got := u64Of(afterBlank.Fields[fieldIdxByCS(afterBlank.Class, csCreated)].Num); got <= blankCreatedBefore {
		t.Fatalf("竿坯版本戳未推进，%d -> %d", blankCreatedBefore, got)
	}
	if got := u64Of(afterGuide.Fields[fieldIdxByCS(afterGuide.Class, csCreated)].Num); got <= guideCreatedBefore {
		t.Fatalf("导环版本戳未推进，%d -> %d", guideCreatedBefore, got)
	}
}

func TestRodWearLegacySnapshot(t *testing.T) {
	srv, db := newRigTestServer(t)
	ctx := t.Context()
	for _, tc := range []struct {
		name                            string
		top, blank, guide, caught, want float64
		rodBreak                        bool
	}{
		{"guide", .75, .875, .75, 0, .875, false},
		{"guide and catch", .7498, .875, .75, .0002, .875, false},
		{"after repair", .9998, 1, 1, .0002, 1, false},
		{"old repair cap with worn blank", .98, .99, 1, .02, .99, false},
		{"repaired guide with unknown wear", .98, .99, 1, .005, .98, false},
		{"worn guide after old repair", .98, .99, .95, .02, .98, false},
		{"cross-repair history is ambiguous", .7598, .932, .76, .0202, .7598, false},
		{"unknown wear", .5, .875, .75, .0002, .5, false},
		{"legacy zero top recovers with live blank", 0, .9, 0, 0, .9, false},
		{"broken", 0, .875, .75, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rod, _ := seedWornWorkshopRod(t, srv, db, 1, tc.top)
			fields := snapshotFields(t, rod.FieldsJSON)
			blank, _ := snapshotPart(t, srv, fields, reelPartCatRodBlank)
			guide, _ := snapshotPart(t, srv, fields, reelPartCatGuides)
			setReelChildDurability(blank, tc.blank)
			setReelChildDurability(guide, tc.guide)
			setWireFloat(fields, rod.WireClass, fieldIdxByCS(rod.WireClass, csDurability), tc.top)
			if err := db.UpdateItemFields(ctx, rod.GUID, snapshotJSON(t, fields), rod.Qty, tc.top, rod.Workmanship, rod.RigGUID); err != nil {
				t.Fatal(err)
			}
			if tc.caught > 0 {
				if err := db.AddItemDamageLog(ctx, store.ItemDamageLog{
					UID: rod.UID, ItemGUID: rod.GUID, ItemID: rod.ItemID, Event: damageEventWear,
					BeforeDurability: ptrFloat64(tc.top + tc.caught), AfterDurability: ptrFloat64(tc.top),
				}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.rodBreak {
				if err := db.AddItemDamageLog(ctx, store.ItemDamageLog{
					UID: rod.UID, ItemGUID: rod.GUID, ItemID: rod.ItemID, Event: damageEventRodBreak,
					BeforeDurability: ptrFloat64(1), AfterDurability: ptrFloat64(0),
				}); err != nil {
					t.Fatal(err)
				}
			}
			for i := 1; i <= 2; i++ {
				if err := srv.RepairItemPhysics(ctx); err != nil {
					t.Fatal(err)
				}
				row := mustItem(t, db, rod.GUID)
				tree, err := srv.ItemToTree(ctx, row)
				if err != nil {
					t.Fatal(err)
				}
				g, _ := snapshotPart(t, srv, tree.Fields, reelPartCatGuides)
				b, _ := snapshotPart(t, srv, tree.Fields, reelPartCatRodBlank)
				life := snapshotFloat(tree.Fields, row.WireClass, csDurability)
				if math.Abs(row.Durability-tc.want) > 1e-7 || math.Abs(life-tc.want) > 1e-7 ||
					math.Abs(reelChildDurability(g)-tc.guide) > 1e-6 || math.Abs(reelChildDurability(b)-tc.blank) > 1e-6 {
					t.Fatalf("第 %d 次启动后整竿=%g 字段=%g 竿坯=%g 导环=%g，期望 %+v", i, row.Durability, life, reelChildDurability(b), reelChildDurability(g), tc)
				}
			}
		})
	}
}
