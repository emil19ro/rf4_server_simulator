package gameserver

import "testing"

func TestHookChangeReleasesBaits(t *testing.T) {
	for name, remove := range map[string]bool{"直接换钩": false, "先拆后装": true} {
		t.Run(name, func(t *testing.T) {
			s, db := newStaticRigTestServer(t)
			ctx := t.Context()
			rod := baitTestRod(t, s)
			old := mountHookForBaitTest(t, s, rod, 0)
			src, child := baitTestMount(t, s, rod, "bloodworm", 5, 350)
			_, last := baitTestMount(t, s, rod, "maggot", 1, 351)
			// 第二槽可以还没有钩饵映射。重挂同一枚钩不应改变两槽。
			opts := rigSetOpts{ParentType: familyRod, EnforceCategory: true, SplitStack: true}
			if r := s.rigSetComponent(ctx, 1000001, rod, catHook, old, 250, opts); r.Rejected || len(s.currentBaits(ctx, rod)) != 2 {
				t.Fatalf("同钩重挂改变了饵位: %+v", r)
			}
			if remove {
				results := s.rigRemoveComponentInstanceAll(ctx, 1000001, rod, catHook, old, 250)
				if len(results) != 3 || results[0].CompGUID != old {
					t.Fatalf("拆钩未一起返回两份饵: %+v", results)
				}
			}
			big, err := s.CreateItem(ctx, 1000001, "c_hook_20715", "backpack", 1)
			if err != nil {
				t.Fatal(err)
			}
			r := s.rigSetComponent(ctx, 1000001, rod, catHook, big.GUID, 250, opts)
			if r.Rejected || r.MountedGUID != big.GUID {
				t.Fatalf("换钩失败: %+v", r)
			}
			if got := s.currentBaits(ctx, rod); len(got) != 0 {
				t.Fatalf("大钩继承了小饵: %v", got)
			}
			if !remove && (!containsGUID(r.RemovedGUIDs, child) || len(r.Released) != 2) {
				t.Fatalf("换钩回包缺少退饵: %+v", r)
			}
			if got := mustItem(t, db, src).Qty; got != 5 {
				t.Fatalf("红虫应退回原堆，剩 %d", got)
			}
			for _, guid := range []string{last, old} {
				if row := mustItem(t, db, guid); row.Container != "backpack" || row.RigGUID != "" {
					t.Fatalf("未退回背包: %+v", row)
				}
			}
			if rodSettingCountForBait(t, db, rod, "bait_hook:%") != 0 {
				t.Fatal("旧钩饵关联未清理")
			}
			if _, err := s.reloadBaitForCast(ctx, 1000001, rod); err != nil || len(s.currentBaits(ctx, rod)) != 0 {
				t.Fatalf("抛竿后旧饵重现: %v", err)
			}
		})
	}
}

func TestHookSizeLimitOnMount(t *testing.T) {
	for _, tc := range []struct {
		name, hookID      string
		baitFirst, reject bool
	}{
		{"红虫上限", "c_hook_20714", false, false},
		{"大钩直接挂红虫", "c_hook_20715", false, true},
		{"先挂红虫再装大钩", "c_hook_20715", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := newStaticRigTestServer(t)
			ctx := t.Context()
			rod := baitTestRod(t, s)
			hook, err := s.CreateItem(ctx, 1000001, tc.hookID, "backpack", 1)
			if err != nil {
				t.Fatal(err)
			}
			bait, err := s.CreateItem(ctx, 1000001, "bloodworm", "backpack", 4)
			if err != nil {
				t.Fatal(err)
			}
			s.mustSetStackCount(t, bait, 4)
			first, second := hook.GUID, bait.GUID
			firstSlot, secondSlot := int64(250), int64(351)
			if tc.baitFirst {
				first, second = second, first
				firstSlot, secondSlot = secondSlot, firstSlot
			}
			opts := rigSetOpts{ParentType: familyRod, EnforceCategory: true, SplitStack: true}
			if r := s.rigSetComponent(ctx, 1000001, rod, 0, first, firstSlot, opts); r.Rejected {
				t.Fatalf("第一件装配失败: %+v", r)
			}
			before := mustItem(t, db, rod).FieldsJSON
			r := s.rigSetComponent(ctx, 1000001, rod, 0, second, secondSlot, opts)
			if r.Rejected != tc.reject {
				t.Fatalf("钩号上限判断错误: %+v", r)
			}
			if tc.reject {
				if mustItem(t, db, rod).FieldsJSON != before || mustItem(t, db, second).Container != "backpack" || (!tc.baitFirst && mustItem(t, db, bait.GUID).Qty != 4) {
					t.Fatal("不兼容装配未完整回滚")
				}
			}
		})
	}
}

func TestHookChangeClearsPendingBait(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	ctx := t.Context()
	rod := baitTestRod(t, s)
	mountHookForBaitTest(t, s, rod, 0)
	src, child := baitTestMount(t, s, rod, "bloodworm", 4, 350)
	if _, err := s.consumeBaitEvent(ctx, 1000001, rod, "bite", []string{child}, false); err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertRodSetting(ctx, rod, "rebait:1", "bloodworm"); err != nil {
		t.Fatal(err)
	}
	mountHookForBaitTest(t, s, rod, 0)
	if got := rodSettingCountForBait(t, db, rod, "rebait:%"); got != 0 {
		t.Fatalf("换钩后仍有 %d 条旧补饵请求", got)
	}
	if _, err := s.reloadBaitForCast(ctx, 1000001, rod); err != nil || len(s.currentBaits(ctx, rod)) != 0 || mustItem(t, db, src).Qty != 3 {
		t.Fatalf("换钩不应退还已消耗的饵或重新补挂: %v", err)
	}
}

func TestHookSizeLimitDiscardsStaleRebait(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	ctx := t.Context()
	rod := baitTestRod(t, s)
	mountArmHook(t, s, rod, 250)
	src, err := s.CreateItem(ctx, 1000001, "bloodworm", "backpack", 4)
	if err != nil {
		t.Fatal(err)
	}
	s.mustSetStackCount(t, src, 4)
	if err := db.UpsertRodSetting(ctx, rod, "rebait:0", "bloodworm"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reloadBaitForCast(ctx, 1000001, rod); err != nil {
		t.Fatal(err)
	}
	if rodSettingCountForBait(t, db, rod, "rebait:%") != 0 || len(s.currentBaits(ctx, rod)) != 0 || mustItem(t, db, src.GUID).Qty != 4 {
		t.Fatal("不兼容的旧补挂请求应清除且不扣库存")
	}
}

func TestHookChangePreservesOtherBranches(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	ctx := t.Context()
	rod := paternosterTestRod(t, s)
	for i := range int64(3) {
		mountArmHook(t, s, rod, 250+i)
	}
	_, first := baitTestMount(t, s, rod, "fb_squid", 4, 300)
	src, _ := baitTestMount(t, s, rod, "fb_bf_saida", 4, 301)
	_, last := baitTestMount(t, s, rod, "fb_shrimp", 4, 302)
	if _, err := s.consumeBaitEvent(ctx, 1000001, rod, "bite", []string{first}, false); err != nil {
		t.Fatal(err)
	}
	// 旧档的补挂序号可能已经被其他钩占用，记录中的实际钩 GUID 仍应优先。
	if _, err := db.SQL.ExecContext(ctx, "UPDATE rod_setting SET key='rebait:1' WHERE guid=? AND key='rebait:0'", rod); err != nil {
		t.Fatal(err)
	}
	mountArmHook(t, s, rod, 251)
	if _, err := s.reloadBaitForCast(ctx, 1000001, rod); err != nil {
		t.Fatal(err)
	}
	comps := s.storedRigComponents(ctx, rod)
	if comps[rigCompKey(catBait, 0)].GUID == "" || comps[rigCompKey(catBait, 1)].GUID != "" || comps[rigCompKey(catBait, 2)].GUID != last || mustItem(t, db, src).Qty != 4 {
		t.Fatalf("只应卸下中间支线的饵，首支线照常补饵: %+v", comps)
	}
}

func TestHookChangeRollsBackOnRefundFailure(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	ctx := t.Context()
	rod := baitTestRod(t, s)
	old := mountHookForBaitTest(t, s, rod, 0)
	src, child := baitTestMount(t, s, rod, "bloodworm", 4, 350)
	next, err := s.CreateItem(ctx, 1000001, "c_hook_20715", "backpack", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.ExecContext(ctx, "CREATE TEMP TRIGGER fail_bait_refund BEFORE DELETE ON item WHEN OLD.item_id='bloodworm' BEGIN SELECT RAISE(ABORT, 'refund failed'); END"); err != nil {
		t.Fatal(err)
	}
	r := s.rigSetComponent(ctx, 1000001, rod, 0, next.GUID, 250, rigSetOpts{ParentType: familyRod, EnforceCategory: true, SplitStack: true})
	comps := s.storedRigComponents(ctx, rod)
	if !r.Rejected || comps[rigCompKey(catHook, 0)].GUID != old || comps[rigCompKey(catBait, 0)].GUID != child || mustItem(t, db, next.GUID).Container != "backpack" || mustItem(t, db, src).Qty != 3 || rodSettingCountForBait(t, db, rod, "bait_hook:%") != 1 {
		t.Fatal("退饵失败后应完整保留原钩、原饵、关联和背包数量")
	}
}
