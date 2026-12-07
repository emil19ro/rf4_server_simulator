package gameserver

import (
	"context"
	"reflect"
	"testing"

	"rf4server/internal/store"
)

// 后台覆盖：10 个槽位的条件原样进入订单模板，版本号带偏移；重置后回退内置报价。
func TestCafeBountyOverrideDrivesTemplates(t *testing.T) {
	t.Parallel()
	srv, db := newEconomyTxTestServer(t)
	importFishStaticForProbe(t, db)
	ctx := context.Background()
	const level = "level_001_lake"
	roster, err := db.CafeRoster(ctx, level)
	if err != nil || len(roster) < 2 {
		t.Fatalf("水域名册不可用: %d %v", len(roster), err)
	}
	slots := make([]store.CafeBountySlot, 0, store.CafeBountySlotCount)
	for i := 0; i < store.CafeBountySlotCount; i++ {
		slots = append(slots, store.CafeBountySlot{
			Slot:          i,
			Species:       roster[i%len(roster)].FishKey,
			MinWeightG:    int64(111 + i),
			Quantity:      int64(1 + i%3),
			RewardCents:   int64(900 + i),
			PeriodSeconds: int64(3600 + 60*i),
		})
	}
	version, err := db.SaveCafeBountyWater(ctx, level, slots, "tester")
	if err != nil || version != 1 {
		t.Fatalf("保存覆盖失败: version=%d err=%v", version, err)
	}

	now := int64(1700000000)
	got, err := srv.cafeTemplates(ctx, level, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != store.CafeBountySlotCount {
		t.Fatalf("订单数错误: %d", len(got))
	}
	for i, o := range got {
		want := slots[i]
		if o.Species != want.Species || o.MinWeightG != want.MinWeightG || o.Quantity != want.Quantity ||
			o.RewardCents != want.RewardCents || o.PeriodSeconds != want.PeriodSeconds {
			t.Fatalf("槽位 %d 未按配置生成: %+v want %+v", i, o, want)
		}
		if o.PhaseSeconds < 0 || o.PhaseSeconds >= o.PeriodSeconds {
			t.Fatalf("槽位 %d 相位非法: %d/%d", i, o.PhaseSeconds, o.PeriodSeconds)
		}
		if o.OfferSize < 1 || o.OfferSize > 4 {
			t.Fatalf("槽位 %d 档位非法: %d", i, o.OfferSize)
		}
		if o.PricingVersion != cafeBountyPricingBase+version {
			t.Fatalf("槽位 %d 版本号错误: %d", i, o.PricingVersion)
		}
	}
	again, err := srv.cafeTemplates(ctx, level, now)
	if err != nil || !reflect.DeepEqual(got, again) {
		t.Fatalf("同一时刻生成不稳定: %v", err)
	}

	// 全局周期缩放只作用于内置报价；后台配置的周期必须原样生效。
	if _, err := db.SQL.Exec(`INSERT OR REPLACE INTO tunables(key,value) VALUES('cafe_order_time_scale','0.5')`); err != nil {
		t.Fatal(err)
	}
	scaled, err := srv.cafeTemplates(ctx, level, now)
	if err != nil || !reflect.DeepEqual(got, scaled) {
		t.Fatalf("后台配置被 time_scale 缩放: %v", err)
	}

	// 立即刷单：版本递增，相位钉到锚点，当前一轮从锚点重新计时。
	version2, refreshedAt, err := db.RefreshCafeBountyWater(ctx, level, "tester")
	if err != nil || version2 != version+1 {
		t.Fatalf("立即刷单失败: version=%d err=%v", version2, err)
	}
	refreshed, err := srv.cafeTemplates(ctx, level, refreshedAt+1)
	if err != nil || len(refreshed) != store.CafeBountySlotCount {
		t.Fatalf("刷单后生成失败: %d %v", len(refreshed), err)
	}
	for i, o := range refreshed {
		if o.PricingVersion != cafeBountyPricingBase+version2 {
			t.Fatalf("槽位 %d 刷单后版本未递增: %d", i, o.PricingVersion)
		}
		if want := refreshedAt % o.PeriodSeconds; o.PhaseSeconds != want {
			t.Fatalf("槽位 %d 相位未锚定: got=%d want=%d", i, o.PhaseSeconds, want)
		}
	}
	refreshedOrders, err := db.GetCafeOrders(ctx, 2, "cafe1", level, refreshedAt+1, 3600, refreshed)
	if err != nil {
		t.Fatal(err)
	}
	for i, order := range refreshedOrders {
		if order.ExpiresAt != refreshedAt+refreshed[i].PeriodSeconds {
			t.Fatalf("槽位 %d 未从刷单时刻重新计时: expires=%d want=%d", i, order.ExpiresAt, refreshedAt+refreshed[i].PeriodSeconds)
		}
	}

	orders, err := db.GetCafeOrders(ctx, 1, "cafe1", level, now, 3600, got)
	if err != nil {
		t.Fatal(err)
	}
	for i, order := range orders {
		if order.RewardCents != slots[i].RewardCents || order.Species != slots[i].Species || order.MinWeightG != slots[i].MinWeightG {
			t.Fatalf("落库订单与配置不一致: %+v", order)
		}
	}

	if _, err := db.ResetCafeBountyWater(ctx, level); err != nil {
		t.Fatal(err)
	}
	fallback, err := srv.cafeTemplates(ctx, level, now)
	if err != nil || len(fallback) != 10 {
		t.Fatalf("重置后未回退内置报价: %d %v", len(fallback), err)
	}
	if fallback[0].PricingVersion != cafeRewards.Version {
		t.Fatalf("重置后版本号仍为覆盖: %d", fallback[0].PricingVersion)
	}
	for _, o := range fallback {
		if o.PricingVersion != cafeRewards.Version {
			t.Fatalf("内置订单混入覆盖版本: %+v", o)
		}
	}

	// 内置水域也要能立即刷单：锚点把相位钉住，订单从锚点重新计时并换一批新行。
	before, err := db.GetCafeOrders(ctx, 3, "cafe1", level, now, 3600, fallback)
	if err != nil {
		t.Fatal(err)
	}
	builtinVersion, anchor, err := db.RefreshCafeBountyWater(ctx, level, "tester")
	if err != nil || builtinVersion != 0 || anchor <= 0 {
		t.Fatalf("内置水域刷单失败: version=%d anchor=%d err=%v", builtinVersion, anchor, err)
	}
	anchored, err := srv.cafeTemplates(ctx, level, anchor+1)
	if err != nil || len(anchored) != 10 {
		t.Fatalf("内置刷单后生成失败: %d %v", len(anchored), err)
	}
	for i, o := range anchored {
		if o.PricingVersion != cafeRewards.Version {
			t.Fatalf("内置刷单不应改版本号: %+v", o)
		}
		want := anchor % o.PeriodSeconds
		if want == fallback[i].PhaseSeconds {
			want = (anchor - 1) % o.PeriodSeconds
		}
		if o.PhaseSeconds != want {
			t.Fatalf("槽位 %d 内置相位未锚定: got=%d want=%d", i, o.PhaseSeconds, want)
		}
	}
	after, err := db.GetCafeOrders(ctx, 3, "cafe1", level, anchor+1, 3600, anchored)
	if err != nil {
		t.Fatal(err)
	}
	for i, order := range after {
		if order.ID == before[i].ID {
			t.Fatalf("槽位 %d 刷单后仍命中旧订单行: %s", i, order.ID)
		}
		if order.ExpiresAt != anchored[i].PhaseSeconds+((anchor+1)-anchored[i].PhaseSeconds)/anchored[i].PeriodSeconds*anchored[i].PeriodSeconds+anchored[i].PeriodSeconds {
			t.Fatalf("槽位 %d 未从锚点重新计时: expires=%d", i, order.ExpiresAt)
		}
	}
	if _, err := db.ResetCafeBountyWater(ctx, level); err != nil {
		t.Fatal(err)
	}
	restored, err := srv.cafeTemplates(ctx, level, now)
	if err != nil || !reflect.DeepEqual(restored, fallback) {
		t.Fatalf("重置锚点后未回到确定性相位: %v", err)
	}
}
