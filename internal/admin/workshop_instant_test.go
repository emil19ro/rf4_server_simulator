package admin

import (
	"net/http/httptest"
	"testing"

	"rf4server/internal/config"
	"rf4server/internal/logging"
)

func TestWorkshopInstantAdminSave(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	if err := db.EnsureAdmin(ctx, "admin", "workshop-test"); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(config.Admin{JWTSecret: "workshop-test"}, db, logging.Discard(), WebFS())
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	token := adminLoginToken(t, ts.URL, "admin", "workshop-test")
	const uid = 1000001
	if _, err := db.EnsureProfile(ctx, uid); err != nil {
		t.Fatal(err)
	}
	before, _ := db.GetProfile(ctx, uid)
	// 装备已移出背包，后台保存时按原工单退款，不等玩家重登。
	job := mustJSON(map[string]any{"GUID": "missing", "ItemID": "spin_5354", "WorkshopID": "workshop_01", "Silver": 345, "Due": 99999})
	if _, err := db.SQL.Exec("INSERT INTO kv(k,v) VALUES('workshop:1000001:missing',?)", job); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"0", "1", "1", "0"} {
		code, body := adminCall(t, ts.URL, "POST", "/api/tunables", token, mustJSON(map[string]string{"key": "workshop_instant_repair", "value": value}))
		if code != 200 {
			t.Fatalf("保存 %s 失败 %d %s", value, code, body)
		}
		if saved, _, err := db.TunableGet(ctx, "workshop_instant_repair"); err != nil || saved != value {
			t.Fatal("开关未持久化")
		}
		if value == "1" {
			if _, found, _ := db.KVGet(ctx, "workshop:1000001:missing"); found {
				t.Fatal("保存后工单仍存在")
			}
		}
	}
	after, _ := db.GetProfile(ctx, uid)
	if after.Silver != before.Silver+345 {
		t.Fatal("旧工单未按原价退款或重复退款")
	}
}
