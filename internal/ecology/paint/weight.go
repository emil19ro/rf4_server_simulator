package paint

import "math"

// WeightAt 返回画笔层对指定鱼在当前落点的权重系数。
// 0 表示这条鱼在此不出；-1 表示没有配置（调用方保持原权重）。
// x/z 为世界坐标（米）；depthKnown/depthM 用于 deep 模式与区域鱼的深度带判定。
//
// 区域鱼的活动区来源按固定优先级自动回落（PR-1 起生效，PR-4 删除兼容分支）：
//  1. 涂格有数据 → 只看涂格，老库行为完全不变（混合态也走涂格）；
//  2. 涂格为空 + 深度带有数据 → 看深度带；
//  3. 两者都空 → 返回 0（不出）。
//
// 判定在本函数内完成，四个调用方（判鱼链 + 后台三诊断接口）无需改动。
func WeightAt(p FishPaint, x, z float64, hasPos, depthKnown bool, depthM float64) float64 {
	if !p.Enabled {
		return -1
	}
	switch p.Mode {
	case "global":
		return float64(p.Weight)
	case "deep":
		if !depthKnown || depthM < p.DeepMinM {
			return 0
		}
		return float64(p.Weight)
	case "area":
		// band 口径：只看深度带，涂格视为旧口径残留，整格判定链跳过。
		// 与 WeightAtBands 的 area 分支逐字一致；开关落地后 PR-4 删 auto 分支只留这段。
		if p.ActivitySource == ActivitySourceBand {
			if len(p.DepthBands) == 0 {
				return 0
			}
			if !depthKnown || p.InDepthBand(depthM) {
				return float64(p.Weight)
			}
			return 0
		}
		// auto 口径（默认，兼容期）：优先级 1：涂格有数据 → 老库口径，逐格判定。
		if len(p.Cells) > 0 {
			if !hasPos || math.IsNaN(x) || math.IsNaN(z) {
				return 0
			}
			gx, gz := int(math.Floor(x/CellM)), int(math.Floor(z/CellM))
			for _, cell := range p.Cells {
				if cell[0] == gx && cell[1] == gz {
					if cell[2] <= 0 {
						return 0
					}
					return float64(cell[2])
				}
			}
			return 0 // 该格没涂 → 此鱼在此不出
		}
		// 优先级 2/3：涂格为空 → 回落深度带；两者都空时 InDepthBand 之外的
		// len==0 检查确保返回 0，不会出现「无活动区却全图出鱼」。
		if len(p.DepthBands) == 0 {
			return 0
		}
		// 拿不到本格水深时按「在活动区」放行，避免水深遮罩缺失把整图鱼干空；
		// 与 WeightAtBands 口径一致。
		if !depthKnown {
			return float64(p.Weight)
		}
		if !p.InDepthBand(depthM) {
			return 0
		}
		return float64(p.Weight)
	}
	return -1
}

// WeightAtBands 是纯「水深活动带」口径的权重计算（新口径）：
// 全域鱼整片水域都在场；deep 鱼沿用旧 WeightAt 的 DeepMinM 判定；
// 区域鱼只有落饵点水深落在 DepthBands 内才在场。
// 本函数不含涂格兼容分支，供后续阶段把判鱼链与后台诊断接口整体切换时使用；
// 本 PR 内还没有调用方，运行时仍走上面的 WeightAt 兼容判定。
func WeightAtBands(p FishPaint, depthKnown bool, depthM float64) float64 {
	if !p.Enabled {
		return -1
	}
	switch p.Mode {
	case "global":
		return float64(p.Weight)
	case "deep":
		// 与 WeightAt 的 deep 分支逐字一致：水深未知或浅于阈值不出。
		if !depthKnown || depthM < p.DeepMinM {
			return 0
		}
		return float64(p.Weight)
	case "area":
		// 没配带 = 没有活动区，这条鱼不出。
		if len(p.DepthBands) == 0 {
			return 0
		}
		// 拿不到本格水深时按「在活动区」放行，避免遮罩缺失把整图鱼干空。
		if !depthKnown {
			return float64(p.Weight)
		}
		if !p.InDepthBand(depthM) {
			return 0
		}
		return float64(p.Weight)
	}
	return -1
}
