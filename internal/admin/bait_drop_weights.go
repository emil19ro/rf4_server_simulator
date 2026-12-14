package admin

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	baitfirst "rf4server/internal/ecology/baitfirst"
	"rf4server/internal/ecology/paint"
	"rf4server/internal/gameserver"
)

// 饵落点查看：按编辑器点选的 8m 格，给出当前鱼饵下所有本图鱼种的点位权重。
// 口径与生态化发鱼链一致：
//   画笔格后的在场鱼基础权重之和 → 概率分母；
//   再由热点/窝料/钓点/环境/食性修正候选分子。
// 分母含不吃这款饵的本格在场鱼；热点与环境等只改分子。
// suppress/inhibit/污染池已废弃；诊断接口只读，不掷骰、不写库。

// baitDropTierBlocked 表示这款饵被规则判定为不吃（无权重）。
const baitDropTierBlocked = 3

type baitDropWeightRow struct {
	FishKey  string `json:"fish_key"`
	FishName string `json:"fish_name"`
	Tier     int    `json:"tier"`
	TierName string `json:"tier_name"`
	// 三档权重（口径见上方注释）：
	//   基础权重 = 纸面权重，任意因子都不含；
	//   热点权重 = 基础权重 × 热点倍率；
	//   真实权重 = 热点权重 × 昼夜/环境 × 食性强度（本行真正用于抽鱼的值）。
	BaseWeight    float64 `json:"base_weight"`
	HotspotWeight float64 `json:"hotspot_weight"`
	RealWeight    float64 `json:"real_weight"`
	// Weight 保留为真实权重的别名，旧调用方无需改。
	Weight float64 `json:"weight"`
	Share  float64 `json:"share"`
	Active bool    `json:"active"`
	Reason string  `json:"reason"`
}

type baitDropEvidence struct {
	bait string
	tier int
	ev   int
}

type baitDropEcology struct {
	enabled   bool
	dietJSON  string
	dielCurve string
	dielMask  int64
}

func baitDropTierName(tier int) string {
	switch tier {
	case baitfirst.TierGood:
		return "好饵组"
	case baitfirst.TierMid:
		return "中饵组"
	case baitfirst.TierBad:
		return "差饵组"
	default:
		return "不吃组"
	}
}

func baitDropFloat(v string, def float64) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return def
	}
	return f
}

func baitDropClamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// fishInfoDropPoint 是三个鱼情诊断接口共用的落点换算：编辑器把鼠标点击的真实
// 世界坐标（米）作为 wx/wz 传来时，直接用它算热点命中，与判鱼 c.x/c.z 同口径；
// 老调用方没传或传了非法值时才回退格中心。gx/gz 仍用于水纹深度查询（水深按格存）。
func fishInfoDropPoint(r *http.Request, gx, gz int) (x, z float64, exact bool) {
	wx, e1 := strconv.ParseFloat(strings.TrimSpace(r.URL.Query().Get("wx")), 64)
	wz, e2 := strconv.ParseFloat(strings.TrimSpace(r.URL.Query().Get("wz")), 64)
	limit := float64(paint.FishCellAbsMax+1) * paint.CellM
	if e1 == nil && e2 == nil && !math.IsNaN(wx) && !math.IsNaN(wz) &&
		!math.IsInf(wx, 0) && !math.IsInf(wz, 0) && math.Abs(wx) <= limit && math.Abs(wz) <= limit {
		return wx, wz, true
	}
	return (float64(gx) + 0.5) * paint.CellM, (float64(gz) + 0.5) * paint.CellM, false
}

func fishInfoPointSource(exact bool) string {
	if exact {
		return "drop_point"
	}
	return "cell_center"
}

// fishInfoHotspotBudget 用当前 paint 包的新几何算一条鱼的热点预算三元组：
// 活动区权重和 S、激活热点权重和 Sh、非热点格最低权重 minCold。
// 单位与判鱼 hotspotActivityFor 一致：面积（m²）× 基础权重。
func fishInfoHotspotBudget(p paint.FishPaint, water []paint.WaterCell) (total, hotSum, minCold float64) {
	w := float64(p.Weight)
	return w * paint.FishActivityArea(&p, water), w * paint.ActiveHotspotArea(p.EffectiveHotspots()), w
}

// fishInfoHotspotHit 判断真实落点是否命中该鱼任一激活热点（圆/方块按半径判），
// 含同科临时点，口径与判鱼 hotspotHitXY 一致。
func fishInfoHotspotHit(p paint.FishPaint, wx, wz float64) bool {
	for _, fp := range p.EffectiveHotspots() {
		if paint.HotspotHit(fp, wx, wz) {
			return true
		}
	}
	return false
}

func fishInfoActiveHotspotCount(p paint.FishPaint) int {
	return paint.ActiveHotspotCount(p.EffectiveHotspots())
}

func (s *Server) ecologyPaintBoosts(ctx context.Context, loc, baseRaw string) map[string]float64 {
	out := map[string]float64{}
	// 默认倍率 = 该鱼稀有度档位基础值（极其罕见 6 / 罕见 8 / 普通 tunable 默认 15）
	// ÷ 昼夜四项和；手改行读库里的值。baseRaw 非法/非正由 BoostBaseForRarity 回落到 15。
	base := baitDropFloat(baseRaw, baitfirst.DefaultBoostBase)
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT p.fish_key,p.weight,COALESCE(b.boost,0),COALESCE(b.source,''),COALESCE(e.diel_curve,''),COALESCE(b.rarity_override,0)
		  FROM fish_paint p
		  LEFT JOIN fish_active_boost b ON b.loc=p.loc AND b.fish_key=p.fish_key
		  LEFT JOIN fish_ecology e ON e.fish_key=p.fish_key
		 WHERE p.loc=?`, loc)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var key, source, curve string
		var weight, stored float64
		var override int64
		if rows.Scan(&key, &weight, &stored, &source, &curve, &override) != nil {
			continue
		}
		var boost float64
		if override > 0 {
			boost = baitfirst.DefaultHotspotBoost(baitfirst.BoostBaseForRarity(override, base), baitfirst.DielCurveSum(curve))
		} else if source == "" || strings.HasPrefix(source, "fish_config_all") {
			boost = baitfirst.DefaultHotspotBoost(baitfirst.BoostBaseForWeight(weight, base), baitfirst.DielCurveSum(curve))
		} else {
			boost = stored
		}
		if boost > 0 {
			out[key] = boost
		}
	}
	return out
}

// hotspotSums 给落点详情/饵排名/鱼获预期共用：算一条鱼的活动区 S、热点 Sh，
// 以及非热点格里最低基础权重 minCold。minCold 是「折算后不低于 1」的约束入口。
func hotspotSums(p paint.FishPaint, hot map[int64]struct{}, water []paint.WaterCell, span int) (total, hotSum, minCold float64) {
	if p.Mode == "area" && len(p.Cells) > 0 {
		for _, c := range p.Cells {
			w := float64(c[2])
			total += w
			if _, hit := hot[paint.CellKey(c[0], c[1])]; hit {
				hotSum += w
			} else if minCold <= 0 || w < minCold {
				minCold = w
			}
		}
		return total, hotSum, minCold
	}
	minCold = float64(p.Weight)
	painted, count, hotCount := false, 0, 0
	for _, cell := range water {
		if cell.Depth <= 0 {
			continue
		}
		painted = true
		if p.Mode == "deep" && float64(cell.Depth) < p.DeepMinM {
			continue
		}
		count++
		if _, ok := hot[paint.CellKey(cell.GX, cell.GZ)]; ok {
			hotCount++
		}
	}
	if !painted {
		count, hotCount = span*span, len(hot)
	}
	total = minCold * float64(count)
	hotSum = minCold * float64(hotCount)
	return total, hotSum, minCold
}

// baitDropDenom 与判鱼共用一个概率分母口径：权重合计不足下限就按下限算。
func baitDropDenom(totalWeight, floor float64) float64 {
	if floor > 0 && totalWeight < floor {
		return floor
	}
	return totalWeight
}

func baitDropLureOnly(dietJSON string) bool {
	var diet map[string]float64
	if json.Unmarshal([]byte(dietJSON), &diet) != nil {
		return false
	}
	lure, other := diet["lure"], 0.0
	for k, v := range diet {
		if k != "lure" && v > other {
			other = v
		}
	}
	return lure >= 0.6 && other < 0.1
}

// baitDropEvaluate 对「一条鱼 × 一款饵」给出档位、偏好强度与中文理由。
// 规则判定与档位排序都复用判鱼侧导出函数，避免预览和实际发鱼两套口径。
func baitDropEvaluate(fishName string, cand baitCatalogEntry, ev []baitDropEvidence, pct map[string]float64, dietJSON string, carnivore bool) (int, float64, string) {
	canonical := gameserver.ExportedCanonicalBaitID(cand.ItemID)
	lureType, baitType := int64(0), int64(0)
	if cand.Category == 17 {
		lureType = cand.Sub
	} else {
		baitType = cand.Sub
	}
	baitName := cand.NameZh
	if baitName == "" {
		baitName = cand.ItemID
	}
	verdict, strength, reason := gameserver.ExportedBaitVerdict(
		fishName, cand.ItemID, baitName, cand.Category, lureType, baitType,
		pct[canonical], evidenceTier(ev, canonical), carnivore)
	tier := baitfirst.TierBad
	switch verdict {
	case "blocked":
		tier = baitDropTierBlocked
	case "bite", "fallback":
		tier = previewTier(fishName, cand.ItemID, ev, pct, canonical, cand.Category == 17 && baitDropLureOnly(dietJSON))
	}
	return tier, strength, reason
}

// handleBaitDropWeights GET /api/fish/bait-drop-weights?loc=&gx=&gz=&bait=
// bait 留空表示「点位鱼情」视角：不做食性过滤，返回本格全部在场鱼及真实权重
// （tier=4、TierName=在场鱼、Weight=真实权重、Share=该鱼在分母中的占比）。
func (s *Server) handleBaitDropWeights(w http.ResponseWriter, r *http.Request) {
	loc := strings.TrimSpace(r.URL.Query().Get("loc"))
	baitID := strings.TrimSpace(r.URL.Query().Get("bait"))
	gx, err1 := strconv.Atoi(r.URL.Query().Get("gx"))
	gz, err2 := strconv.Atoi(r.URL.Query().Get("gz"))
	cat, _ := strconv.ParseInt(r.URL.Query().Get("cat"), 10, 64)
	sub, _ := strconv.ParseInt(r.URL.Query().Get("sub"), 10, 64)
	if loc == "" || err1 != nil || err2 != nil {
		httpError(w, 400, "参数错误：需要 loc、gx、gz")
		return
	}
	if gx < -paint.FishCellAbsMax || gx > paint.FishCellAbsMax || gz < -paint.FishCellAbsMax || gz > paint.FishCellAbsMax {
		httpError(w, 400, "格子坐标超出合理范围")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()

	tunables, _ := s.db.TunableList(ctx)
	denomFloor := 0.0
	if strings.TrimSpace(tunables["bait_first_denom_floor_enabled"]) == "1" {
		denomFloor = baitDropClamp(baitDropFloat(tunables["bait_first_denom_floor"], 124), 1, 100000)
	}
	zoneOn := strings.TrimSpace(tunables["fish_active_zone_enabled"]) == "1"
	ecologyOn := strings.TrimSpace(tunables["fish_ecology_enabled"]) == "1"
	hour := gameserver.ExportedWorldHour(time.Now().Unix())

	roster, err := s.db.LocRoster(ctx, loc)
	if err != nil || len(roster) == 0 {
		httpError(w, 500, "读取本图鱼种名册失败")
		return
	}
	names := map[string]string{}
	if rows, e := s.db.SQL.QueryContext(ctx, `SELECT fish_key,COALESCE(fish_zh,'') FROM loc_wiki_fish WHERE loc=?`, loc); e == nil {
		for rows.Next() {
			var k, n string
			if rows.Scan(&k, &n) == nil {
				names[k] = n
			}
		}
		rows.Close()
	}

	paints := map[string]paint.FishPaint{}
	if all, e := s.db.ListFishPaint(ctx, loc); e == nil {
		for _, p := range all {
			paints[p.FishKey] = p
		}
	}
	overrides, _ := s.db.FishWeightOverrides(ctx, loc)

	// 落点水深只取编辑器手涂格；没涂水域的图按深度未知处理（全域鱼不受影响）。
	depth := 0.0
	depthKnown := false
	if water, e := s.db.ListFishWaterCells(ctx, loc); e == nil {
		for _, c := range water {
			if c.GX == gx && c.GZ == gz {
				depth, depthKnown = float64(c.Depth), c.Depth > 0
				break
			}
		}
	}

	ecology := map[string]baitDropEcology{}
	if rows, e := s.db.SQL.QueryContext(ctx,
		`SELECT fish_key,COALESCE(diet_json,'{}'),COALESCE(diel_curve,''),COALESCE(diel_mask,0),COALESCE(enabled,0) FROM fish_ecology`); e == nil {
		for rows.Next() {
			var key, diet, curve string
			var mask int64
			var enabled int
			if rows.Scan(&key, &diet, &curve, &mask, &enabled) == nil {
				ecology[key] = baitDropEcology{enabled: enabled == 1, dietJSON: diet, dielCurve: curve, dielMask: mask}
			}
		}
		rows.Close()
	}

	// 聚团强度真源按 (水域,鱼种) 读；默认行按全局基础值÷昼夜四项和。
	boostByFish := s.ecologyPaintBoosts(ctx, loc, tunables["fish_hotspot_boost_base"])
	// 水纹整表只查一次：落点水深与热点预算共用同一份结果。
	water, _ := s.db.ListFishWaterCells(ctx, loc)

	// 生态化权重链（与判鱼 bait_first_roll.go 同序）：
	//   点位基础权重（roster/override/paint）→ 激活热点（固定点几何）零和聚团 → 环境咬钩意愿。
	// suppress / inhibit / 污染池已废弃。
	x, z, exactPoint := fishInfoDropPoint(r, gx, gz)
	// denomBase 为本格在场鱼基础权重之和（手涂后、热点前），与判鱼共用同一求和函数。
	dielOf := func(key string) float64 {
		if !ecologyOn {
			return 1
		}
		row := ecology[key]
		return gameserver.ExportedFishDielWeight(key, hour, row.dielCurve, row.dielMask)
	}
	denomKeys := make([]string, 0, len(roster))
	denomWts := make([]float64, 0, len(roster))
	// 三档权重口径：baseW 纸面；hotW = baseW × 热点因子；realW = hotW × 昼夜。
	baseWeights := make(map[string]float64, len(roster))
	hotWeights := make(map[string]float64, len(roster))
	realWeights := make(map[string]float64, len(roster))
	hotspotFactor := map[string]float64{}
	hotspotActive := map[string]bool{}
	for _, r := range roster {
		key := r.FishKey
		baseW := r.Catches
		if ov, ok := overrides[key]; ok {
			if ov.Enabled && ov.Weight > 0 {
				baseW = ov.Weight
			} else {
				baseW = 0
			}
		}
		p, hasPaint := paints[key]
		if hasPaint {
			if pw := paint.WeightAt(p, x, z, true, depthKnown, depth); pw >= 0 {
				baseW = pw
			}
		}
		if baseW <= 0 || math.IsNaN(baseW) || math.IsInf(baseW, 0) {
			continue
		}

		// 热点零和折算：口径与判鱼一致——面积预算 + 落点是否在激活固定点内。
		if zoneOn && hasPaint && p.ZoneEnabled && paint.ActiveHotspotArea(p.EffectiveHotspots()) > 0 {
			total, hotSum, minCold := fishInfoHotspotBudget(p, water)
			boost := boostByFish[key]
			if boost <= 0 {
				boost = baitDropFloat(tunables["fish_active_zone_boost"], 6)
			}
			if hf, cf, active := baitfirst.ClusterRedistributeWithFloor(total, hotSum, minCold, boost); active {
				// 「热点区」标记只表示当前落点真的命中这条鱼的激活热点，
				// 不能拿「这条鱼配了热点」冒充——否则点地图上任何位置都全鱼带标记。
				inHot := fishInfoHotspotHit(p, x, z)
				if inHot {
					hotspotFactor[key] = hf
				} else {
					hotspotFactor[key] = cf
				}
				hotspotActive[key] = inHot
			}
		}
		// 分母收在场鱼的基准权重（热点前），与判鱼 baitFirstPointDenominator 同源；
		// 热点零和只进分子 realW，p>1 由抽鱼链 clamp 兜底，不靠放大分母压占比例。
		denomKeys = append(denomKeys, key)
		denomWts = append(denomWts, baseW)
		hotW := baseW
		if f, ok := hotspotFactor[key]; ok {
			hotW = baseW * f
		}
		realW := hotW * dielOf(key)
		baseWeights[key] = baseW
		hotWeights[key] = hotW
		if realW > 0 && !math.IsNaN(realW) && !math.IsInf(realW, 0) {
			realWeights[key] = realW
		}
	}
	denomBase := gameserver.ExportedBaitFirstDenomSum(denomKeys, denomWts)

	// companion 证据与官服渔获占比共同决定好/中/差档，顺序与 baitFirstTier 一致。
	evidence := map[string][]baitDropEvidence{}
	if rows, e := s.db.SQL.QueryContext(ctx, `SELECT fish_key,bait_id,tier,evidence FROM companion_bait_fish`); e == nil {
		for rows.Next() {
			var fish, bait string
			var tier, ev int
			if rows.Scan(&fish, &bait, &tier, &ev) == nil {
				evidence[fish] = append(evidence[fish], baitDropEvidence{bait: bait, tier: tier, ev: ev})
			}
		}
		rows.Close()
	}
	official := map[string]map[string]float64{}
	if rows, e := s.db.SQL.QueryContext(ctx,
		`SELECT fish_key,bait_id,COUNT(*) FROM rf4records_catch WHERE fish_key<>'' AND bait_id<>'' GROUP BY fish_key,bait_id`); e == nil {
		for rows.Next() {
			var fish, bait string
			var n float64
			if rows.Scan(&fish, &bait, &n) == nil {
				if official[fish] == nil {
					official[fish] = map[string]float64{}
				}
				official[fish][gameserver.ExportedCanonicalBaitID(bait)] = n
			}
		}
		rows.Close()
	}
	// 占比分母用该鱼全部有效纪录，避免只按返回行归一化。
	totals := map[string]float64{}
	for fish, byBait := range official {
		total := 0.0
		for _, n := range byBait {
			total += n
		}
		if total > 0 {
			for bait := range byBait {
				byBait[bait] = byBait[bait] / total * 100
			}
		}
		totals[fish] = total
	}

	allBaits, _ := s.loadBaitCatalog(ctx)
	candidates := make([]baitCatalogEntry, 0, 1)
	baitName := baitID
	if baitID == "" {
		// 未选饵：不评估食性，只列本格在场鱼。
		baitName = "点位全部鱼（未选饵）"
	} else if baitID == "__series__" {
		// 系列汇总：在当前大类/二级系列里逐饵评估，每条鱼取最好的一档。
		for _, b := range allBaits {
			if cat != 0 && b.Category != cat {
				continue
			}
			if sub != 0 && b.Sub != sub {
				continue
			}
			candidates = append(candidates, b)
		}
		if len(candidates) == 0 {
			httpError(w, 400, "这个系列没有可用鱼饵")
			return
		}
		if sub != 0 {
			baitName = baitSubLabel(cat, sub) + "（系列汇总）"
		} else if cat != 0 {
			baitName = baitCategoryLabel(cat) + "（系列汇总）"
		} else {
			baitName = "全部鱼饵（系列汇总）"
		}
	} else {
		catalog := baitCatalogEntry{}
		want := gameserver.ExportedCanonicalBaitID(baitID)
		for _, b := range allBaits {
			if b.ItemID == baitID || gameserver.ExportedCanonicalBaitID(b.ItemID) == want {
				catalog = b
				break
			}
		}
		if catalog.ItemID == "" {
			catalog.ItemID = baitID
		}
		candidates = append(candidates, catalog)
		if catalog.NameZh != "" {
			baitName = catalog.NameZh
		}
	}

	rows := make([]baitDropWeightRow, 0, len(roster))
	presentWeight := 0.0 // 点位上所有会出现的鱼的真实权重合计（含不吃这款饵的鱼）
	for _, r := range roster {
		key := r.FishKey
		// 真实权重已在上面算好（热点 × 昼夜）；这里只再叠食性强度。
		realW, exists := realWeights[key]
		if !exists {
			continue
		}
		eco := ecology[key]
		active := hotspotActive[key]
		baseW := baseWeights[key]
		hotW := hotWeights[key]
		if realW <= 0 {
			continue
		}
		// 分母取样在食性判定之前：鱼都在场，不吃饵的鱼也要撑大分母。
		presentWeight += realW

		// 未选饵的点位鱼情：直接给真实权重，不做食性过滤。
		if baitID == "" {
			rows = append(rows, baitDropWeightRow{
				FishKey: key, FishName: names[key], Tier: 4, TierName: "在场鱼",
				BaseWeight: baseW, HotspotWeight: hotW, RealWeight: realW, Weight: realW,
				Active: active, Reason: "本格在场鱼（未选饵）",
			})
			continue
		}

		bestTier, bestWeight, bestReason := baitDropTierBlocked, 0.0, ""
		carnivore := gameserver.ExportedCarnivoreByDiet(eco.dietJSON)
		for _, cand := range candidates {
			tier, strength, reason := baitDropEvaluate(
				names[key], cand, evidence[key], official[key], eco.dietJSON, carnivore)
			effective := realW
			if tier == baitDropTierBlocked || strength <= 0 {
				effective = 0
			} else {
				effective *= strength
			}
			// 系列汇总取「档位最好、同档权重最高」的那一款饵。
			if tier < bestTier || (tier == bestTier && effective > bestWeight) {
				bestTier, bestWeight, bestReason = tier, effective, reason
			}
		}
		rows = append(rows, baitDropWeightRow{
			FishKey: key, FishName: names[key], Tier: bestTier, TierName: baitDropTierName(bestTier),
			BaseWeight: baseW, HotspotWeight: hotW, RealWeight: bestWeight, Weight: bestWeight,
			Active: active, Reason: bestReason,
		})
	}

	// totalWeight 仍是吃这款饵的有效权重合计，仅作展示；
	// denom 由 denomBase 计算；presentWeight 仅作诊断展示。
	totalWeight := 0.0
	for _, row := range rows {
		if row.Weight > 0 {
			totalWeight += row.Weight
		}
	}
	denom := baitDropDenom(denomBase, denomFloor)
	if denom > 0 {
		for i := range rows {
			rows[i].Share = rows[i].Weight / denom * 100
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Tier != rows[j].Tier {
			return rows[i].Tier < rows[j].Tier
		}
		if math.Abs(rows[i].Weight-rows[j].Weight) > 1e-9 {
			return rows[i].Weight > rows[j].Weight
		}
		return rows[i].FishKey < rows[j].FishKey
	})

	writeJSON(w, map[string]any{
		"loc": loc, "gx": gx, "gz": gz, "wx": x, "wz": z, "point_source": fishInfoPointSource(exactPoint),
		"bait": baitID, "bait_name": baitName,
		"hour": hour, "zone_on": zoneOn,
		"denom_floor": denomFloor, "denom": denom, "denom_base": denomBase,
		"present_weight": presentWeight, "total_weight": totalWeight,
		"rows": rows,
	})
}

// evidenceTier 把当前饵在 companion 表里的证据档喂给规则判定，和判鱼缓存同源。
func evidenceTier(ev []baitDropEvidence, canonical string) int {
	for _, e := range ev {
		if gameserver.ExportedCanonicalBaitID(e.bait) == canonical {
			return e.tier
		}
	}
	return 0
}

// previewTier 与判鱼 baitFirstTier 同源：companion 证据等级直接决定档位，
// 无证据时用官服占比兜底。不再按「全表排名前 3」分档——现网每鱼数百款证据饵
// 会让好饵/中饵两档实际消失。
func previewTier(fishKey, baitID string, ev []baitDropEvidence, pct map[string]float64, canonical string, lureOnly bool) int {
	best, found := baitfirst.TierBad, false
	for _, e := range ev {
		if gameserver.ExportedCanonicalBaitID(e.bait) != canonical {
			continue
		}
		tier := gameserver.ExportedEvidenceTierToBaitTier(e.tier)
		if !found || tier < best {
			best = tier
		}
		found = true
	}
	if found {
		return best
	}
	for bait, p := range pct {
		if gameserver.ExportedCanonicalBaitID(bait) != canonical || p <= 0 {
			continue
		}
		if p >= 5 {
			return baitfirst.TierGood
		}
		return baitfirst.TierMid
	}
	if lureOnly {
		return baitfirst.TierGood
	}
	return baitfirst.TierBad
}
