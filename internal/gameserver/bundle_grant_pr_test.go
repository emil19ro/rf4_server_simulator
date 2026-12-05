package gameserver

import (
	"context"
	"testing"

	"rf4server/internal/config"
	"rf4server/internal/logging"
	"rf4server/internal/proto"
	"rf4server/internal/store"
)

const bundleTestPlace = "level_012_north_sea"

// bundleTestEnv 建一个接真实静态库的服务器与小号；附赠物品定义全部来自
// server_data/static.sqlite3，避免用测试自造定义掩盖清单错误。
func bundleTestEnv(t *testing.T, gold int64) (*Server, *store.DB, int64) {
	t.Helper()
	db := openStaticTestDB(t)
	srv := NewServer(config.Game{Tunnel: config.Tunnel{PSK: "bundle"}}, logging.Discard(), nil)
	srv.SetDB(db)
	const uid = int64(2201)
	if _, err := db.EnsureProfile(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`UPDATE profile SET gold=? WHERE uid=?`, gold, uid); err != nil {
		t.Fatal(err)
	}
	return srv, db, uid
}

func callNorthSeaBuyout(srv *Server, uid, price int64) ([]byte, bool) {
	tree := proto.Args524(proto.StrVal(bundleTestPlace), proto.U32(3), proto.U64(uint64(price)))
	return hPlaceBuyoutTx(economyTestCtx(srv, uid, tree))
}

func bundleTestGold(t *testing.T, db *store.DB, uid int64) int64 {
	t.Helper()
	var gold int64
	if err := db.SQL.QueryRow(`SELECT gold FROM profile WHERE uid=?`, uid).Scan(&gold); err != nil {
		t.Fatal(err)
	}
	return gold
}

func bundleTestAccess(t *testing.T, db *store.DB, uid int64, place string) int {
	t.Helper()
	var n int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM place_access WHERE uid=? AND place=? AND kind='buyout'`,
		uid, place).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func bundleTestItemCount(t *testing.T, db *store.DB, uid int64) int {
	t.Helper()
	var n int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM item WHERE uid=?`, uid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func bundleTestItemQty(t *testing.T, db *store.DB, uid int64, itemID string) int64 {
	t.Helper()
	var qty int64
	if err := db.SQL.QueryRow(`SELECT COALESCE(SUM(qty),0) FROM item WHERE uid=? AND item_id=?`,
		uid, itemID).Scan(&qty); err != nil {
		t.Fatal(err)
	}
	return qty
}

func bundleTestTierRows(t *testing.T, db *store.DB, uid int64, itemID string) int {
	t.Helper()
	var n int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM item WHERE uid=? AND item_id=?`,
		uid, itemID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func bundleTestMarked(t *testing.T, db *store.DB, uid, price int64) bool {
	t.Helper()
	var n int
	if err := db.SQL.QueryRow(`SELECT COUNT(*) FROM kv WHERE k=?`,
		bundlePurchaseKey(uid, bundleTestPlace, price)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// 首次买断北海 179.90：扣款、授权、附赠物品与购买标记在同一事务里落库。
// 物品清单来自 box_sea_baits（12 种海鱼饵）+ 装备 + 技能书 + 10 张船票。
func TestPlaceBuyoutGrantsNorthSeaBundleAtomically(t *testing.T) {
	srv, db, uid := bundleTestEnv(t, 40000)
	body, ok := callNorthSeaBuyout(srv, uid, 17990)
	if !ok || len(body) == 0 {
		t.Fatalf("3/37 买断应回 307: ok=%v body=%x", ok, body)
	}
	if got := bundleTestGold(t, db, uid); got != 22010 {
		t.Fatalf("金币扣款不符: got=%d want=22010", got)
	}
	if got := bundleTestAccess(t, db, uid, bundleTestPlace); got != 1 {
		t.Fatalf("地图未买断: %d", got)
	}
	// 2 件装备 + 技能书 + 12 种海鱼饵 + 10 张船票 = 25 行。
	if got := bundleTestItemCount(t, db, uid); got != 25 {
		t.Fatalf("附赠物品件数不符: got=%d want=25", got)
	}
	for item, want := range map[string]int64{
		"fb_lf_makrel": 30, // 定义单位量 30
		"fb_bf_makrel": 10, // 定义单位量 10
		"fb_lugworm":   30,
		"fb_scallop":   30,
	} {
		if got := bundleTestItemQty(t, db, uid, item); got != want {
			t.Fatalf("%s 数量不符: got=%d want=%d", item, got, want)
		}
	}
	if got := bundleTestTierRows(t, db, uid, "ticket_boat_norw_sea_a_120"); got != 10 {
		t.Fatalf("船票应为 10 张实例: got=%d", got)
	}
	var total, distinct int
	if err := db.SQL.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT slot) FROM item WHERE uid=? AND container='backpack'`,
		uid).Scan(&total, &distinct); err != nil {
		t.Fatal(err)
	}
	if total != distinct {
		t.Fatalf("槽位有重复：物品 %d 件，不同槽位只有 %d 个", total, distinct)
	}
	if !bundleTestMarked(t, db, uid, 17990) {
		t.Fatal("购买标记未写入")
	}
}

// 已拥有地图再买同一档：按档价收款并发道具；重复请求不再扣款、不再增发。
func TestPlaceBuyoutOwnedMapGrantsBundleOnce(t *testing.T) {
	srv, db, uid := bundleTestEnv(t, 40000)
	if err := db.PlaceAccessInsert(context.Background(), uid, bundleTestPlace, "buyout"); err != nil {
		t.Fatal(err)
	}
	if _, ok := callNorthSeaBuyout(srv, uid, 17990); !ok {
		t.Fatal("已拥有地图的捆绑包购买应成功")
	}
	if got := bundleTestGold(t, db, uid); got != 22010 {
		t.Fatalf("已拥有地图购买也应按档价扣款: got=%d want=22010", got)
	}
	if got := bundleTestItemCount(t, db, uid); got != 25 {
		t.Fatalf("已拥有地图购买应发附赠物品: got=%d want=25", got)
	}
	if _, ok := callNorthSeaBuyout(srv, uid, 17990); !ok {
		t.Fatal("重复购买应回档案")
	}
	if got := bundleTestGold(t, db, uid); got != 22010 {
		t.Fatalf("重复购买不得二次扣款: got=%d", got)
	}
	if got := bundleTestItemCount(t, db, uid); got != 25 {
		t.Fatalf("重复购买不得二次发放: got=%d", got)
	}
}

// 金币不足：不扣款、不授权、不发奖、不写购买标记。
func TestPlaceBuyoutInsufficientFundsGrantsNothing(t *testing.T) {
	srv, db, uid := bundleTestEnv(t, 100)
	if _, ok := callNorthSeaBuyout(srv, uid, 17990); !ok {
		t.Fatal("余额不足仍应回档案")
	}
	if got := bundleTestGold(t, db, uid); got != 100 {
		t.Fatalf("余额不足不得扣款: got=%d", got)
	}
	if got := bundleTestAccess(t, db, uid, bundleTestPlace); got != 0 {
		t.Fatalf("余额不足不得授权: %d", got)
	}
	if got := bundleTestItemCount(t, db, uid); got != 0 {
		t.Fatalf("余额不足不得发附赠物品: %d", got)
	}
	if bundleTestMarked(t, db, uid, 17990) {
		t.Fatal("余额不足不得写购买标记")
	}
}

// 价格与静态表不符：什么都不发生。
func TestPlaceBuyoutInvalidPriceGrantsNothing(t *testing.T) {
	srv, db, uid := bundleTestEnv(t, 40000)
	if _, ok := callNorthSeaBuyout(srv, uid, 1234); !ok {
		t.Fatal("价格不符仍应回档案")
	}
	if got := bundleTestGold(t, db, uid); got != 40000 {
		t.Fatalf("价格不符不得扣款: got=%d", got)
	}
	if got := bundleTestAccess(t, db, uid, bundleTestPlace); got != 0 {
		t.Fatalf("价格不符不得授权: %d", got)
	}
	if got := bundleTestItemCount(t, db, uid); got != 0 {
		t.Fatalf("价格不符不得发附赠物品: %d", got)
	}
}

// 发放中途插入失败：金币、授权、道具、购买标记全部回滚。
func TestPlaceBuyoutBundleGrantFailureRollsBack(t *testing.T) {
	srv, db, uid := bundleTestEnv(t, 40000)
	if _, err := db.SQL.Exec(`CREATE TRIGGER bundle_ticket_fail BEFORE INSERT ON item
		WHEN NEW.item_id='ticket_boat_norw_sea_a_120' BEGIN SELECT RAISE(ABORT,'boom'); END`); err != nil {
		t.Skipf("无法创建测试触发器: %v", err)
	}
	// 失败按业务错误返回（不要求回 307），关键是状态全部回滚。
	_, _ = callNorthSeaBuyout(srv, uid, 17990)
	if got := bundleTestGold(t, db, uid); got != 40000 {
		t.Fatalf("发奖失败必须回滚扣款: got=%d", got)
	}
	if got := bundleTestAccess(t, db, uid, bundleTestPlace); got != 0 {
		t.Fatalf("发奖失败必须回滚授权: %d", got)
	}
	if got := bundleTestItemCount(t, db, uid); got != 0 {
		t.Fatalf("发奖失败必须回滚道具: %d", got)
	}
	if bundleTestMarked(t, db, uid, 17990) {
		t.Fatal("发奖失败不得残留购买标记")
	}
}

// 已有同类饵料堆：附赠数量按定义单位量累加，而不是只加条目数量。
func TestPlaceBuyoutAddsFullBaitUnitsToExistingStack(t *testing.T) {
	srv, db, uid := bundleTestEnv(t, 40000)
	if _, err := srv.CreateItem(context.Background(), uid, "fb_lf_makrel", "backpack", 1); err != nil {
		t.Fatal(err)
	}
	if got := bundleTestItemQty(t, db, uid, "fb_lf_makrel"); got != 30 {
		t.Fatalf("预置堆数量不符: got=%d want=30", got)
	}
	if _, ok := callNorthSeaBuyout(srv, uid, 17990); !ok {
		t.Fatal("买断应回档案")
	}
	if got := bundleTestItemQty(t, db, uid, "fb_lf_makrel"); got != 60 {
		t.Fatalf("已有堆应按定义单位量累加: got=%d want=60", got)
	}
}

// 热配置里任一内含物构造失败：整单拒绝，不扣款、不授权、不发奖、不写标记。
func TestPlaceBuyoutRejectsIncompleteBundlePlan(t *testing.T) {
	srv, db, uid := bundleTestEnv(t, 40000)
	raw := `[{"place":"level_012_north_sea","price":17990,"name":"坏清单",` +
		`"items":[{"item_id":"fb_shrimp","qty":1},{"item_id":"no_such_item","qty":1}]}]`
	if _, err := db.SQL.Exec(`INSERT INTO kv(k,v) VALUES('bundle_defs',?)
		ON CONFLICT(k) DO UPDATE SET v=excluded.v`, raw); err != nil {
		t.Fatal(err)
	}
	// 失败按业务错误返回（ExpectResponse=false 时不发送），这里只校验状态未变。
	_, _ = callNorthSeaBuyout(srv, uid, 17990)
	if got := bundleTestGold(t, db, uid); got != 40000 {
		t.Fatalf("清单不完整不得扣款: got=%d", got)
	}
	if got := bundleTestAccess(t, db, uid, bundleTestPlace); got != 0 {
		t.Fatalf("清单不完整不得授权: %d", got)
	}
	if got := bundleTestItemCount(t, db, uid); got != 0 {
		t.Fatalf("清单不完整不得发道具: %d", got)
	}
	if bundleTestMarked(t, db, uid, 17990) {
		t.Fatal("清单不完整不得写购买标记")
	}
}

// 没有捆绑包配置的地图（铜湖）仍只买权限、不发道具。
func TestPlaceBuyoutWithoutBundleDefOnlyGrantsAccess(t *testing.T) {
	db := openStaticTestDB(t)
	srv := NewServer(config.Game{Tunnel: config.Tunnel{PSK: "bundle"}}, logging.Discard(), nil)
	srv.SetDB(db)
	const uid = int64(2202)
	if _, err := db.EnsureProfile(context.Background(), uid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(`UPDATE profile SET gold=? WHERE uid=?`, 20000, uid); err != nil {
		t.Fatal(err)
	}
	tree := proto.Args524(proto.StrVal("level_018_moskitnoe"), proto.U32(3), proto.U64(8990))
	if _, ok := hPlaceBuyoutTx(economyTestCtx(srv, uid, tree)); !ok {
		t.Fatal("铜湖买断应回 307")
	}
	if got := bundleTestItemCount(t, db, uid); got != 0 {
		t.Fatalf("未配置捆绑包的地图不应发道具: %d", got)
	}
	if got := bundleTestAccess(t, db, uid, "level_018_moskitnoe"); got != 1 {
		t.Fatalf("铜湖买断未授权: %d", got)
	}
}
