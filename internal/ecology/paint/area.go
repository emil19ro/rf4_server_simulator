package paint

import (
	"math"
	"strconv"
	"strings"
	"sync"
)

// DepthHistogram 是「水深(米) → 该深度的水域格子数」。
// 每张图读一次水域遮罩得到直方图，之后算活动区面积只查表求和。
type DepthHistogram map[int]int

// BuildDepthHistogram 从水域格统计深度直方图（depth<=0 的格子不算水域）。
// WaterCell.Depth 是整米：0.05~0.7 这类小数浅水带在面积路径不会命中（没有
// 整米格可落）；判鱼路径走 FishPaint.InDepthBand 的浮点比较，不受此限制。
func BuildDepthHistogram(cells []WaterCell) DepthHistogram {
	h := make(DepthHistogram, 16)
	for _, c := range cells {
		if c.Depth <= 0 {
			continue
		}
		h[c.Depth]++
	}
	return h
}

// CellsInBand 返回水深落在任一活动带内的格子数；空带 = 0（没有活动区）。
func (h DepthHistogram) CellsInBand(bands [][2]float64) int {
	if len(h) == 0 || len(bands) == 0 {
		return 0
	}
	n := 0
	for d, c := range h {
		f := float64(d)
		for _, b := range bands {
			lo, hi := b[0], b[1]
			if lo > hi {
				lo, hi = hi, lo
			}
			if f >= lo && f <= hi {
				n += c
				break
			}
		}
	}
	return n
}

// Total 返回水域总格子数。
func (h DepthHistogram) Total() int {
	n := 0
	for _, c := range h {
		n += c
	}
	return n
}

// HotspotHit 判断落点是否落在某个热点几何内：
// 路亚（Shape="lure"）是以点位为中心、r 为半边长的方块；round 和空 Shape
// 一律按半径 r 的圆处理。空 Shape 不在这里按钓法推断，调用方需先显式解析。
// 半径为 0 时按 0 处理（不覆盖任何格子）。
func HotspotHit(fp FixedPoint, wx, wz float64) bool {
	r := fp.Radius
	if r <= 0 {
		return false
	}
	dx := math.Abs(wx - fp.X)
	dz := math.Abs(wz - fp.Z)
	if fp.Shape == "lure" {
		return dx <= r && dz <= r
	}
	return dx*dx+dz*dz <= r*r
}

// HotspotNearest 返回包含该落点、且圆心离它最近的热点下标（-1 = 一个都没命中）。
// 固定点写入时用它判断「这个点属于哪个热点」。热点允许重叠，必须取最近的圆心，
// 否则会被相邻的大热点抢走身份，把两个热点折成一个。
func HotspotNearest(points []FixedPoint, wx, wz float64) int {
	best, bestD := -1, math.Inf(1)
	for i := range points {
		if !HotspotHit(points[i], wx, wz) {
			continue
		}
		d := math.Hypot(wx-points[i].X, wz-points[i].Z)
		if d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

// ActiveHotspotCount 返回这条鱼激活热点（未休眠且半径 > 0）的个数。
// 等于固定点理论上限：一个热点只承载一个固定点。
func ActiveHotspotCount(points []FixedPoint) int {
	n := 0
	for _, fp := range points {
		if fp.Dormant || fp.Radius <= 0 {
			continue
		}
		n++
	}
	return n
}

// ActivityCells 返回这条鱼的活动区格子数：
// 全域鱼 = 全图水域格子；deep 鱼 = 水深不低于 DeepMinM 的水域格子；
// 区域鱼 = 水深活动带覆盖到的格子数。deepMinM 可选，省略时按 Validate 默认值 8。
func ActivityCells(mode string, hist DepthHistogram, bands [][2]float64, deepMinM ...float64) int {
	switch mode {
	case "area":
		return hist.CellsInBand(bands)
	case "deep":
		minDepth := 8.0
		if len(deepMinM) > 0 {
			minDepth = deepMinM[0]
		}
		n := 0
		for d, c := range hist {
			if float64(d) >= minDepth {
				n += c
			}
		}
		return n
	default:
		return hist.Total()
	}
}

// CellArea 是单个基础格的面积（平方米）。
const CellArea = CellM * CellM

// ActivityArea 是活动区面积（平方米）：格子面积 × 合适水深的格子数。
// 活动区只是抽象参数（水层适配了多少格），不在图上存在实体。
// 注意本函数只按 mode/深度带算，不含涂格口径；需要跟随判鱼 WeightAt 口径的
// 场景（如休眠预算分母）请用 FishActivityArea。
func ActivityArea(mode string, hist DepthHistogram, bands [][2]float64, deepMinM ...float64) float64 {
	return CellArea * float64(ActivityCells(mode, hist, bands, deepMinM...))
}

// FishActivityArea 按一条鱼的实际活动区口径算面积（平方米），与判鱼 WeightAt 同源：
//   - global：全图水域格子；
//   - deep：水深不低于逐鱼 deep_min_m 的水域格子；
//   - area + band：只看深度带覆盖的水域格子，涂格视为旧口径残留不参与；
//   - area + auto：涂格有数据 → 只数涂格中权重>0 的有效格（老库口径，混合态也走涂格）；
//     涂格空 → 回落深度带；两者都空 → 0。
//
// 休眠预算的分母必须走本函数，否则涂格态区域鱼会因深度带为空得到 actArea=0、
// 整段跳过预算（复审 P2-1）。auto 涂格分支是兼容分支，PR-4 随 WeightAt 的
// auto 分支一并删除，届时本函数只留深度带/全域/deep 三支。
func FishActivityArea(p *FishPaint, hist DepthHistogram) float64 {
	if p == nil {
		return 0
	}
	switch p.Mode {
	case "area":
		if p.ActivitySource != ActivitySourceBand && len(p.Cells) > 0 {
			// auto 涂格优先：活动区就是涂过的格子，按格子数（非权重和）算面积。
			// 与判鱼 WeightAt 同源：WeightAt 对 cell[2]<=0 返回 0（该格不出鱼），
			// 这里也必须跳过权重<=0 的格，否则导入/历史脏数据里 0 权重格会
			// 把分母撑大、少休眠。正常路径 SavePaint 已校验逐格权重>=1，两者等价。
			n := 0
			for _, c := range p.Cells {
				if c[2] > 0 {
					n++
				}
			}
			return CellArea * float64(n)
		}
		return CellArea * float64(hist.CellsInBand(p.DepthBands))
	case "deep":
		return ActivityArea("deep", hist, nil, p.DeepMinM)
	default:
		return ActivityArea(p.Mode, hist, nil)
	}
}

// HotspotArea 是单个热点的实际覆盖面积：Shape="lure" 方块 4r²，其余（含空 Shape）圆 πr²。
// 热点是真存在于图上的点，面积按几何算，不能用格子数代替（圆面积不是格面积的整倍数）。
func HotspotArea(fp FixedPoint) float64 {
	if fp.Radius <= 0 {
		return 0
	}
	if fp.Shape == "lure" {
		return 4 * fp.Radius * fp.Radius
	}
	return math.Pi * fp.Radius * fp.Radius
}

// hotspotAreaCache 缓存「同一批热点几何」的并集面积：
// 采样不便宜，但热点配置在两次保存之间不变，按几何签名缓存即可，
// 判鱼时只付一次采样成本。
var hotspotAreaCache sync.Map // sig -> float64

func areaSig(points []FixedPoint) string {
	var b strings.Builder
	for _, fp := range points {
		if fp.Dormant || fp.Radius <= 0 {
			continue
		}
		b.WriteString(strconv.FormatFloat(fp.X, 'f', 1, 64))
		b.WriteByte(',')
		b.WriteString(strconv.FormatFloat(fp.Z, 'f', 1, 64))
		b.WriteByte(',')
		b.WriteString(strconv.FormatFloat(fp.Radius, 'f', 1, 64))
		if fp.Shape == "lure" {
			b.WriteByte('L')
		} else {
			b.WriteByte('C')
		}
		b.WriteByte(';')
	}
	return b.String()
}

// maxUnionSampleCells 是并集采样的包围盒格数上限（0.5 m 网格）。
// 热点跨度很大时包围盒面积按跨度平方增长，全量采样会拖慢判鱼热路径；超过此上限
// 退化为「逐热点面积求和」：高估重叠区（把重叠算多次），但成本 O(n) 且与跨度无关。
// 正常热点半径 ≤200 m、有限个点时包围盒远小于此值，仍走精确采样。
const maxUnionSampleCells = 4_000_000

// ActiveHotspotArea 是这条鱼所有激活热点的面积，重叠区域只算一次。
// 圆/方块混合没有解析并集公式，这里按 0.5 m 网格采样估算，精度受采样分辨率限制；
// 结果按几何签名缓存，避免判鱼热路径重复采样。包围盒超过 maxUnionSampleCells
// 时退化为逐热点面积求和（高估重叠，但不会随跨度平方增长）。
func ActiveHotspotArea(points []FixedPoint) float64 {
	sig := areaSig(points)
	if sig == "" {
		return 0
	}
	if v, ok := hotspotAreaCache.Load(sig); ok {
		return v.(float64)
	}
	live := make([]FixedPoint, 0, len(points))
	for _, fp := range points {
		if fp.Dormant || fp.Radius <= 0 {
			continue
		}
		live = append(live, fp)
	}
	var area float64
	switch len(live) {
	case 0:
		area = 0
	case 1:
		area = HotspotArea(live[0])
	default:
		// 圆和方块都是 ±r 的包围盒（方块 r 就是半边长）。
		minX, minZ := math.Inf(1), math.Inf(1)
		maxX, maxZ := math.Inf(-1), math.Inf(-1)
		for _, fp := range live {
			r := fp.Radius
			minX = math.Min(minX, fp.X-r)
			minZ = math.Min(minZ, fp.Z-r)
			maxX = math.Max(maxX, fp.X+r)
			maxZ = math.Max(maxZ, fp.Z+r)
		}
		const step = 0.5
		spanX, spanZ := maxX-minX, maxZ-minZ
		// 格数按包围盒估算，提前截断防止极端跨度把采样拖成平方级。
		if (spanX/step+1)*(spanZ/step+1) > maxUnionSampleCells {
			for _, fp := range live {
				area += HotspotArea(fp)
			}
		} else {
			hits := 0
			for x := minX + step/2; x < maxX; x += step {
				for z := minZ + step/2; z < maxZ; z += step {
					for _, fp := range live {
						if HotspotHit(fp, x, z) {
							hits++
							break
						}
					}
				}
			}
			area = float64(hits) * step * step
		}
	}
	hotspotAreaCache.Store(sig, area)
	return area
}
