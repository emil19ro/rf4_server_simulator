package gameserver

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"testing"

	"rf4server/internal/proto"
	"rf4server/internal/store"
)

func checkWorkshopHours(t *testing.T, c *Ctx, guid string, want uint32) {
	t.Helper()
	view := &Ctx{Sess: c.Sess, Tree: proto.Args524(proto.Guid(guid)), Log: c.Log}
	body, ok := hWorkshopDiag(view)
	diag, _, err := proto.DecodeValue(body, 0, c.Sess.Table())
	if !ok || err != nil || diag.Fields[1].Val.ArgCount() == 0 {
		t.Fatalf("工坊诊断失败 %v", err)
	}
	for _, part := range diag.Fields[1].Val.Items {
		for _, offer := range part.Fields[5].Val.Items {
			if got := offer.Fields[3].U32(); got != want {
				t.Fatalf("工期 %d，期望 %d", got, want)
			}
		}
	}
}

func TestWorkshopInstantPayment(t *testing.T) {
	c, row := timedOrderFixture(t)
	ctx := t.Context()
	s := c.Sess
	db := s.Srv.DB
	checkWorkshopHours(t, c, row.GUID, 2)
	if err := db.TunableSet(ctx, "workshop_instant_repair", "1", "test"); err != nil {
		t.Fatal(err)
	}
	checkWorkshopHours(t, c, row.GUID, 0)
	if _, ok := workshopOrder(c, true); !ok {
		t.Fatal("预览失败")
	}
	before, _ := db.GetProfile(ctx, s.Userid)
	if before.Silver != 1000000 || mustItem(t, db, row.GUID).FieldsJSON != row.FieldsJSON {
		t.Fatal("预览提前结算")
	}
	h := newReceiptTestSession(t, s.Srv, 71, "instant-workshop")
	req, err := proto.EncodeValue(c.Tree, s.Table())
	if err != nil {
		t.Fatal(err)
	}
	send := func() []byte { h.send(21, 4, 42, req, 0); return waitReceiptResponse(t, h).Body }
	body := send()
	tree, _, err := proto.DecodeValue(body, 0, s.Table())
	if err != nil || tree == nil || tree.Class != row.WireClass {
		t.Fatalf("确认响应无装备 %v", err)
	}
	checkWorkshopTimer(t, tree, 0)
	if reelChildDurability(reelMechanism(tree.Fields)) != 1 {
		t.Fatal("确认仍显示旧磨损")
	}
	if _, _, err = db.KVGet(ctx, workshopKey(row.UID, row.GUID)); err != sql.ErrNoRows {
		t.Fatal("秒修仍保留工单")
	}
	fresh := mustItem(t, db, row.GUID)
	paid, _ := db.GetProfile(ctx, s.Userid)
	if paid.Silver >= before.Silver || fresh.FieldsJSON == row.FieldsJSON || reelChildDurability(reelMechanism(snapshotFields(t, fresh.FieldsJSON))) != 1 {
		t.Fatal("未即时扣费修好")
	}
	if !bytes.Equal(body, send()) {
		t.Fatal("重放回执变化")
	}
	after, _ := db.GetProfile(ctx, s.Userid)
	if after.Silver != paid.Silver || mustItem(t, db, row.GUID).FieldsJSON != fresh.FieldsJSON {
		t.Fatal("重放重复结算")
	}
	workshopResultView(t, s, "workshop_01", 1)
	if err := db.TunableSet(ctx, "workshop_instant_repair", "0", "test"); err != nil {
		t.Fatal(err)
	}
	checkWorkshopHours(t, c, row.GUID, 2)
	_, bearing := snapshotPart(t, s.Srv, snapshotFields(t, fresh.FieldsJSON), reelPartCatBearing)
	c.Tree = snapshotWorkshopRequestPart(row.GUID, uint32(reelPartCatBearing), bearing.ItemID, 0)
	if _, ok := hWorkshopOrder(c); !ok {
		t.Fatal("恢复计时后接单失败")
	}
	if job, err := s.Srv.workshopJob(ctx, row.UID, row.GUID); err != nil || job == nil || job.Due-db.PlaySeconds(ctx, row.UID) != 300 {
		t.Fatal("关闭后未恢复原工期")
	}
}

func TestWorkshopInstantPending(t *testing.T) {
	c, row := timedOrderFixture(t)
	s := c.Sess
	db := s.Srv.DB
	ctx := t.Context()
	if _, ok := hWorkshopOrder(c); !ok {
		t.Fatal("下单失败")
	}
	raw, _, err := db.KVGet(ctx, workshopKey(row.UID, row.GUID))
	var old workshopJob
	if err != nil || json.Unmarshal([]byte(raw), &old) != nil {
		t.Fatal("缺少原计时工单")
	}
	paid, _ := db.GetProfile(ctx, row.UID)
	// 另一玩家的装备在维修期间又发生了磨损，应按原币种退款。
	other := newProbeSess(s.Srv)
	other.Userid++
	if _, err := db.EnsureProfile(ctx, other.Userid); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateBalance(ctx, other.Userid, 1000000, 0, 0); err != nil {
		t.Fatal(err)
	}
	second := *row
	second.UID = other.Userid
	second.GUID = "12345678123456781234567812345678"
	if err := db.InsertItem(ctx, &second); err != nil {
		t.Fatal(err)
	}
	_, gear := snapshotPart(t, s.Srv, snapshotFields(t, row.FieldsJSON), reelPartCatGear)
	order := &Ctx{Sess: other, Main: 21, Sub: 4, Tree: snapshotWorkshopRequestPart(second.GUID, 52, gear.ItemID, 0), Log: c.Log}
	if _, ok := hWorkshopOrder(order); !ok {
		t.Fatal("第二位玩家下单失败")
	}
	if err := db.SetItemDurability(ctx, second.GUID, .17); err != nil {
		t.Fatal(err)
	}
	s.Close("gateway_close")
	enable := func() error {
		tx, err := db.SQL.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := db.TunableSetTx(ctx, tx, WorkshopInstantKey, "1", "test"); err != nil {
			return err
		}
		if err := CompletePendingWorkshopTx(ctx, db, tx); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err := db.SQL.Exec("CREATE TRIGGER block_notify BEFORE INSERT ON admin_queue BEGIN SELECT RAISE(ABORT,'blocked'); END"); err != nil {
		t.Fatal(err)
	}
	if enable() == nil {
		t.Fatal("通知失败仍然提交")
	}
	if on, err := workshopInstant(ctx, db.SQL); err != nil || on || mustItem(t, db, row.GUID).FieldsJSON != row.FieldsJSON {
		t.Fatal("开关与装备没有一起回滚")
	}
	if _, err := db.SQL.Exec("DROP TRIGGER block_notify"); err != nil {
		t.Fatal(err)
	}
	if err := enable(); err != nil {
		t.Fatal(err)
	}
	if err := enable(); err != nil {
		t.Fatal(err)
	}
	if err := s.finishWorkshop(ctx, old, raw); err != nil {
		t.Fatal(err)
	}
	fresh := mustItem(t, db, row.GUID)
	after, _ := db.GetProfile(ctx, row.UID)
	if after.Silver != paid.Silver || reelChildDurability(reelMechanism(snapshotFields(t, fresh.FieldsJSON))) != 1 {
		t.Fatal("离线工单未修复或被重复扣费")
	}
	refund, _ := db.GetProfile(ctx, other.Userid)
	if refund.Silver != 1000000 || mustItem(t, db, second.GUID).Durability != .17 {
		t.Fatal("冲突退款错误")
	}
	var pending int
	if err := db.SQL.QueryRow("SELECT COUNT(*) FROM kv WHERE k GLOB 'workshop:*'").Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("遗留工单 %d，%v", pending, err)
	}
	want := map[string]string{row.GUID: "workshop_complete", second.GUID: "workshop_refund"}
	for {
		payload, ok, err := db.QueuePop(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		var cmd store.AdminCommand
		if err := json.Unmarshal([]byte(payload), &cmd); err != nil || len(cmd.GUIDs) != 1 || want[cmd.GUIDs[0]] != cmd.Op {
			t.Fatalf("通知不符 %s", payload)
		}
		delete(want, cmd.GUIDs[0])
	}
	if len(want) > 0 {
		t.Fatal("缺少通知", want)
	}
	workshopResultView(t, newProbeSess(s.Srv), "workshop_01", 1)
}
