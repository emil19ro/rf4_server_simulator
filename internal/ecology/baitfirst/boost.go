package baitfirst

import (
	"encoding/json"
	"math"
)

// 热点倍率的档位基础值：极其罕见 6、罕见 8、普通 15。
// 旧版 3/6/12 是开发期占位参数，不是运营基线。
const (
	BoostRareBase     = 6
	BoostUncommonBase = 8
	BoostCommonBase   = 15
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
func BoostBaseForRarity(rarityClass int64) float64 {
	switch rarityClass {
	case 1:
		return BoostRareBase
	case 2:
		return BoostUncommonBase
	default:
		return BoostCommonBase
	}
}

// DielCurveSum 解析昼夜曲线四项系数并求和：每项先夹到 0~1 再相加。
// 解析失败、长度不是 4 或和不为正时按全天活跃四项和 4 处理。
func DielCurveSum(raw string) float64 {
	var values []float64
	if err := json.Unmarshal([]byte(raw), &values); err != nil || len(values) != 4 {
		return 4
	}
	sum := 0.0
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		sum += v
	}
	if sum <= 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return 4
	}
	return sum
}

// HotspotBoostFor 返回该鱼的热点倍率与稀有度档位：
// 档位基础值 ÷ 昼夜四项和，保留两位小数，作为固定值落库/下发。
func HotspotBoostFor(weight float64, dielCurve string) (float64, int64) {
	rarity := RarityClassForWeight(weight)
	boost := math.Round(BoostBaseForRarity(rarity)/DielCurveSum(dielCurve)*100) / 100
	return boost, rarity
}
