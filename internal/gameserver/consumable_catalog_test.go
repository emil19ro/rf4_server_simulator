package gameserver

import (
	"math"
	"testing"

	"rf4server/internal/store"
)

// 从发布用静态库枚举，不能只测已经进恢复表的物品，否则漏配的新品永远不会被测到。
func TestConsumableCatalogUse(t *testing.T) {
	s, db := newStaticRigTestServer(t)
	const uid = 1000001
	if _, err := db.EnsureProfile(t.Context(), uid); err != nil {
		t.Fatal(err)
	}
	rows, err := db.SQL.QueryContext(t.Context(), `SELECT item_id FROM item_def
		WHERE category=26 AND json_extract(attrs_json,'$.fopbhlmkcpe') IN (1,2) ORDER BY item_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil || len(ids) == 0 {
		t.Fatalf("读取食品、饮品目录: n=%d err=%v", len(ids), err)
	}
	for i, id := range ids {
		t.Run(id, func(t *testing.T) {
			setConditionForUse(t, s, store.PlayerCondition{Primary: .50, Secondary: .30, Comfort: .10})
			item, err := s.CreateItem(t.Context(), uid, id, "backpack", 2)
			if err != nil {
				t.Fatal(err)
			}
			energy, satiety, comfort := .50, .30, .10
			qty, pushes := item.Qty-1, 2
			_, alcohol := drinkRuleForItem(id) // 酒类清单另有独立测试
			switch id {
			case "barm_ff", "black_pepper_ff", "cornflour_bp", "feedadds_wheat", "ff_black_tea",
				"ff_cornflour", "ff_gv_spices", "ff_ins_coffe", "ff_pasta", "ff_pearl_barley",
				"ff_salt", "ff_semolina", "ff_sugar", "ff_sun_oil", "ff_wheat_flour", "food_drymilk",
				"food_gorokh", "food_hercules", "food_rice", "grechka", "wheatflour_bp",
				"barrel_kvas", "pil_bottle": // 烹饪原料及两个无容量、无使用标记的饮品定义
				qty, pushes = item.Qty, 0
			case "ab_tea_can", "ab_tea_can_g", "ab_tea_can2", "thermos_tea":
				comfort = .40
			case "big_coffee", "big_coffee_can", "big_coffee_can25", "big_coffee_can26",
				"big_coffee_can_g", "fcb_coffee_can", "fcb_coffee_can2", "brand_coffe",
				"small_coffee", "thermos_coffee":
				energy, satiety = .65, .45
			case "food_cacao", "thermos_cacao":
				energy, satiety = .55, .65
			default:
				if alcohol {
					pushes = 1
				} else {
					satiety = .55
				}
			}
			ctx := drinkUseTestCtx(t, s, uint32(i+1), item.GUID, 0)
			body, ok := hItemUse(ctx)
			if !ok || len(body) == 0 || len(ctx.afterResponse) != pushes {
				t.Errorf("4/8 handled=%v body=%d pushes=%d want=%d", ok, len(body), len(ctx.afterResponse), pushes)
			}
			got, err := db.EnsurePlayerCondition(t.Context(), uid)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got.Secondary-satiety) > 1e-9 || math.Abs(got.Primary-energy) > 1e-9 || math.Abs(got.Comfort-comfort) > 1e-9 {
				t.Errorf("饱食/精力/舒适=%g/%g/%g，期望 %g/%g/%g", got.Secondary, got.Primary, got.Comfort, satiety, energy, comfort)
			}
			if alcohol {
				var n int
				if err := db.SQL.QueryRow("SELECT COUNT(*) FROM drink_bonus_effect WHERE source_guid=?", item.GUID).Scan(&n); err != nil || n != 1 {
					t.Errorf("酒兴记录=%d err=%v", n, err)
				}
			}
			drinkUseTestQty(t, s, item.GUID, qty, 0)
		})
	}
}
