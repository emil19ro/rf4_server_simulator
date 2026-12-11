package baitfirst

import (
	"encoding/json"
	"math"
)

// 热点倍率的档位基础值：极其罕见 6、罕见 8、普通默认 15。
// 旧版 3/6/12 是开发期占位参数，不是运营基线。
// 普通档基础值缺省为 BoostCommonBase，可由可调输入 fish_hotspot_boost_base 覆盖；
// 6/8 两档固定，不受可调值影响。
const (
	BoostRareBase     = 6
	BoostUncommonBase = 8
	BoostCommonBase   = 15
	DefaultBoostBase  = BoostCommonBase
)

// RarityClassForWeight 按画笔基础权重返回稀有度档位（1 极其罕见、2 罕见、4 普通）。
func RarityClassForWeight(weight float64) int64 {
	switch {
	case weight <= 5:
		return 1
	case weight <= 12:
		return 2
	default:
		return 4
	}
}

// BoostBaseForRarity 返回档位对应的基础值。
// commonBase 是普通档的可调基础值（tunable fish_hotspot_boost_base，缺省 15），必传：
// 调用方必须显式决定用可调值还是缺省值，不能漏传后被静默按 15 处理。
// 非法（NaN/Inf/非正）时回落到 BoostCommonBase，只影响普通档，6/8 两档固定不变。
func BoostBaseForRarity(rarityClass int64, commonBase float64) float64 {
	if math.IsNaN(commonBase) || math.IsInf(commonBase, 0) || commonBase <= 0 {
		commonBase = BoostCommonBase
	}
	switch rarityClass {
	case 1:
		return BoostRareBase
	case 2:
		return BoostUncommonBase
	default:
		return commonBase
	}
}

// BoostBaseForWeight 按权重直接取该鱼基础值（RarityClassForWeight + BoostBaseForRarity 的封装）。
func BoostBaseForWeight(weight float64, commonBase float64) float64 {
	return BoostBaseForRarity(RarityClassForWeight(weight), commonBase)
}

// DielCurveSum 返回昼夜四项系数之和，作为热点倍率的除数。
// 四项直接相加，不逐项夹取、不对合法和设下界；曲线缺失、非法 JSON、长度不是 4
// 或和≤0 时按全天活跃返回 4。
// 取值域 [1,4] 由数据契约保证：每条鱼至少有一个活跃时段且该时段系数非 0，
// 不活跃时段可为 0、单项上限为 1。契约外的脏数据由上述兜底收敛，不静默夹取。
func DielCurveSum(raw string) float64 {
	var values []float64
	if err := json.Unmarshal([]byte(raw), &values); err != nil || len(values) != 4 {
		return 4
	}
	sum := 0.0
	for _, v := range values {
		sum += v
	}
	if math.IsNaN(sum) || math.IsInf(sum, 0) || sum <= 0 {
		return 4
	}
	return sum
}

// DefaultHotspotBoost 按「档位基础值 ÷ 昼夜四项和」算倍率，两位小数收敛。
// base 由 BoostBaseForRarity/BoostBaseForWeight 给出（非法可调值已在其内回落），
// 本函数不为 base 兜底，调用方须保证它是正的有限数。
// dielSum 由 DielCurveSum 给出（契约取值域 [1,4]）；另对 <=0/NaN/Inf 兜底为 4，
// 防止脏数据绕过 DielCurveSum 时裸除得到无穷大倍率并落库。
func DefaultHotspotBoost(base, dielSum float64) float64 {
	if math.IsNaN(dielSum) || math.IsInf(dielSum, 0) || dielSum <= 0 {
		dielSum = 4
	}
	return math.Round(base/dielSum*100) / 100
}

// HotspotBoostFor 返回该鱼的热点倍率与稀有度档位（普通档用缺省基础值 15）：
// 档位基础值 ÷ 昼夜四项和，保留两位小数，作为固定值落库/下发。
// 需要逐鱼可调基础值时，调用方用 BoostBaseForWeight + DefaultHotspotBoost 自行组装。
func HotspotBoostFor(weight float64, dielCurve string) (float64, int64) {
	rarity := RarityClassForWeight(weight)
	boost := DefaultHotspotBoost(BoostBaseForRarity(rarity, DefaultBoostBase), DielCurveSum(dielCurve))
	return boost, rarity
}
