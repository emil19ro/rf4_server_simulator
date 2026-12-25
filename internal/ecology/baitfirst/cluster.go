package baitfirst

import "math"

// 权重参数精度：后台生态编辑器按两位小数显示与填写，零和折算也收敛到这一位。
const ClusterPrecision = 0.01

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v/ClusterPrecision) * ClusterPrecision
}

// ClusterRedistributeFromSums 计算「零和聚团」的两个折算因子。
//
// S 是一条鱼在其活动区内所有格的基础权重之和（即抽象鱼数 N 的权重代理），
// Sh 是其中被聚团格（热点/窝点）占的权重和，boost 是聚团强度（>1）。
// 折算后：聚团格 ×hotFactor，其余格 ×coldFactor，按剩余权重计算非聚团格的倍率。
//
//	hotFactor  = round2(boost)，并夹到 S/Sh 按两位小数向下取整的上限以内，
//	             保证 hotFactor*Sh <= S 且 coldFactor >= 0；
//	coldFactor = round2((S - hotFactor*Sh) / (S - Sh))。
//
// 约束：必须至少有一格活动区在聚团格之外（Sh < S），对应「热点不得覆盖
// 整个活动区」；聚团格为空或 boost<=1 时视为不开聚团（两个因子都为 1）。
// 冷区倍率舍入到两位小数后，合计权重可能与 S 有尾差。
func ClusterRedistributeFromSums(S, Sh, boost float64) (hotFactor, coldFactor float64, active bool) {
	if math.IsNaN(S) || math.IsInf(S, 0) || math.IsNaN(Sh) || math.IsInf(Sh, 0) ||
		math.IsNaN(boost) || math.IsInf(boost, 0) || S <= 0 || Sh <= 0 || Sh >= S || boost <= 1 {
		return 1, 1, false
	}
	b := round2(boost)
	if math.IsInf(b, 1) {
		b = boost // 放大到百分位时溢出，此量级已无小数部分。
	}
	// 只在超量时夹取，避免重新舍入已经满足保底约束的倍率。
	if b*Sh > S {
		// 先取最近的百分位，再检查是否需要退一档。直接截断会把
		// 23/10*100 的浮点近似值 229.999… 错截为 229。
		limit := S / Sh
		units := math.Round(limit * 100)
		if units/100 > limit {
			units--
		}
		b = min(units/100, limit) // limit 放大到百分位时也可能溢出。
		// 即使恰好在上限，浮点乘法也可能略微超量（如 1.10 × 100）。
		if b*Sh > S {
			b = math.Nextafter(b, 0)
		}
	}
	if b <= 1 {
		return 1, 1, false
	}
	cold := round2((S - b*Sh) / (S - Sh))
	if cold < 0 {
		cold = 0
	}
	return b, cold, true
}

// ClusterMinCellWeight 是任何鱼在自身活动区内任一格折算后的最低权重。
// 2026-12-03 拍板：涂热点与设倍率都必须保证非热点格不低于 1，
// 宁可截低实际倍率，也不让一格里的这条鱼被压没。
const ClusterMinCellWeight = 1.0

// ClusterMaxBoost 返回在给定活动区总权重 S、热点权重和 Sh、非热点格最低
// 基础权重 minCold 下，允许的最大聚团倍率（两位小数向下取整）。
// 约束：coldFactor = (S-b*Sh)/(S-Sh) 经 0.01 舍入后仍满足
// minCold*coldFactor >= 1。无合法聚团空间时返回 1（等价于不聚团）。
func ClusterMaxBoost(S, Sh, minCold float64) float64 {
	if math.IsNaN(S) || math.IsInf(S, 0) || math.IsNaN(Sh) || math.IsInf(Sh, 0) ||
		math.IsNaN(minCold) || math.IsInf(minCold, 0) ||
		S <= 0 || Sh <= 0 || Sh >= S {
		return 1
	}
	if minCold < ClusterMinCellWeight {
		minCold = ClusterMinCellWeight
	}
	// coldFactor 按两位小数落地，所以先把 1/minCold 向上抬到两位再反推倍率。
	needCold := math.Ceil(ClusterMinCellWeight/minCold*100) / 100
	maxB := math.Floor((S-needCold*(S-Sh))/Sh*100) / 100
	if maxB < 1 {
		return 1
	}
	return maxB
}

// ClusterRedistributeWithFloor 与 ClusterRedistributeFromSums 同口径，
// 但额外保证折算后非热点格最低权重不低于 ClusterMinCellWeight。
// 判鱼和后台落点详情共用此折算。
func ClusterRedistributeWithFloor(S, Sh, minCold, boost float64) (hotFactor, coldFactor float64, active bool) {
	cap := ClusterMaxBoost(S, Sh, minCold)
	if cap <= 1 {
		return 1, 1, false
	}
	if math.IsNaN(boost) || math.IsInf(boost, 0) {
		boost = 1
	}
	if boost > cap {
		boost = cap
	}
	return ClusterRedistributeFromSums(S, Sh, boost)
}

// ClusterRedistribute 是 ClusterRedistributeFromSums 的逐格版本，weights 是
// 活动区各格基础权重，hot 标记该格是否属于聚团格。两者长度必须一致。
func ClusterRedistribute(weights []float64, hot []bool, boost float64) (hotFactor, coldFactor float64, active bool) {
	if len(weights) == 0 || len(hot) != len(weights) {
		return 1, 1, false
	}
	var S, Sh float64
	hotCells, coldCells := 0, 0
	for i, w := range weights {
		if w <= 0 || math.IsNaN(w) || math.IsInf(w, 0) {
			continue
		}
		S += w
		if hot[i] {
			Sh += w
			hotCells++
		} else {
			coldCells++
		}
	}
	// 至少一格活动区留在聚团格外，热点全覆盖视为没有热点。
	if hotCells == 0 || coldCells == 0 {
		return 1, 1, false
	}
	return ClusterRedistributeFromSums(S, Sh, boost)
}
