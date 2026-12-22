package gameserver

import (
	"context"
	_ "embed"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/url"
	"slices"
	"strings"
)

//go:embed assets/species_natural_history.tsv
var speciesNaturalHistoryTSV string

type naturalHistory struct {
	layer, escape string
	food          []string
	confidence    float64
}

var speciesNaturalHistory = loadSpeciesNaturalHistory()

func loadSpeciesNaturalHistory() map[string]naturalHistory {
	rows, err := parseSpeciesNaturalHistory(speciesNaturalHistoryTSV)
	if err != nil {
		panic(err) // 编译进服务端的静态表，测试与生产使用同一个解析器。
	}
	return rows
}

func parseSpeciesNaturalHistory(data string) (map[string]naturalHistory, error) {
	reader := csv.NewReader(strings.NewReader(data))
	reader.Comma = '\t'
	reader.Comment = '#'
	reader.FieldsPerRecord = 10
	out := make(map[string]naturalHistory)
	for line := 1; ; line++ {
		r, err := reader.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("species natural history row %d: %w", line, err)
		}
		k := r[0]
		if _, duplicate := out[k]; duplicate || k == "" || strings.ToLower(k) != k || strings.ContainsAny(k, " \t") {
			return nil, fmt.Errorf("invalid or duplicate species key %q", k)
		}
		var conf float64
		switch r[2] {
		case "exact", "variant":
			conf = 1
		case "proxy":
			conf = .55
		case "unknown":
			conf = 0
		default:
			return nil, fmt.Errorf("%s: unknown identification %q", k, r[2])
		}
		valid := func(v string, options ...string) bool { return slices.Contains(options, v) }
		if !valid(r[3], "surface", "mid", "bottom", "mixed") ||
			!valid(r[5], "sprint", "cruise", "ambush", "dive", "roll", "pulse", "passive") {
			return nil, fmt.Errorf("%s: invalid layer or escape %q/%q", k, r[3], r[5])
		}
		food := strings.Split(r[4], ",")
		seen := map[string]bool{}
		for _, f := range food {
			if !valid(f, "fish", "invert", "shell", "plant", "plankton", "detritus") || seen[f] || len(food) > 4 {
				return nil, fmt.Errorf("%s: invalid diet %q", k, r[4])
			}
			seen[f] = true
		}
		if r[1] == "" || r[6] == "" || r[7] == "" {
			return nil, fmt.Errorf("%s: missing evidence or design notes", k)
		}
		if r[8] == r[9] {
			return nil, fmt.Errorf("%s: duplicate references", k)
		}
		for _, ref := range r[8:] {
			u, err := url.Parse(ref)
			if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
				return nil, fmt.Errorf("%s: invalid reference %q", k, ref)
			}
		}
		out[k] = naturalHistory{r[3], r[5], food, conf}
	}
}

const builtInEcologySource = "local-sim:deterministic-v3"

func naturalLayerProfile(p fishEcologyProfile) fishEcologyProfile {
	h := speciesNaturalHistory[p.FishKey]
	if h.confidence == 0 || p.Source != builtInEcologySource {
		return p
	}
	var layers [3]float64
	switch h.layer {
	case "surface":
		layers = [3]float64{0, .16, .52}
	case "mid":
		layers = [3]float64{.18, .51, .85}
	case "bottom":
		layers = [3]float64{.50, .86, 1}
	case "mixed":
		// 随水体、季节和年龄换层的鱼保留现有档案范围。
		return p
	}
	blend := func(from, to float64) float64 { return from + .80*h.confidence*(to-from) }
	p.LayerMin = blend(p.LayerMin, layers[0])
	p.LayerPref = blend(p.LayerPref, layers[1])
	p.LayerMax = blend(p.LayerMax, layers[2])
	return p
}

// 通用饵类型 1 同时包含粮食、贝与肉，按实际物品分类。香精味和
// 配方不明的成品饵保留原有实测权重。
func naturalHookFood(b ruleBait) string {
	if b.category != catBait {
		return ""
	}
	switch b.id {
	case "bait_dreissena", "unio_crassus", "fb_mussel", "fb_scallop":
		return "shell"
	case "crab_meat", "crawfish_meat":
		return "invert"
	case "fish_pieces", "caviar":
		return "fish"
	case "corn", "peas", "potato", "wheat_grain", "watergrass", "cabbage", "sunflower_cake", "bread":
		return "plant"
	}
	switch b.baitType {
	case 2, 6, 7, 12, 16:
		return "invert"
	case 3, 4, 14, 15:
		// 蛙与活鱼都是较大的活动猎物。蛙是否允许仍由吃饵清单决定。
		return "fish"
	case 11, 13:
		return "plant"
	}
	return ""
}

func (h naturalHistory) foodAffinity(food string) float64 {
	if food == "" || h.confidence == 0 {
		return 1
	}
	match := .82
	if i := slices.Index(h.food, food); i >= 0 {
		match = [...]float64{1.18, 1.08, 1.02, 1}[i]
	}
	return 1 + h.confidence*(match-1)
}

// 按评分链实际留下的钩饵加权。多饵取最合口的一款，不因饵的数量而叠乘。
// eligible 为 nil 时用于不启用规则的判鱼路径。
func (s *Server) naturalHookWeight(ctx context.Context, c fishRollContext, key string, eligible []string) float64 {
	if s.tunableF("fish_ecology_enabled", 0) != 1 {
		return 1
	}
	h := speciesNaturalHistory[key]
	if h.confidence == 0 {
		return 1
	}
	ids := c.baits
	if eligible != nil {
		ids = eligible
	}
	best := 0.0
	gated := c.baitScores[key].eligible
	for _, id := range ids {
		if gated != nil && !slices.Contains(gated, id) {
			continue
		}
		b, ok := s.cachedBaitDefinition(ctx, c, id)
		if ok {
			best = math.Max(best, h.foodAffinity(naturalHookFood(b)))
		}
	}
	if best == 0 {
		return 1
	}
	return best
}

// applyNaturalBaitAttribution keeps mixed-bait catch attribution consistent with
// the natural-food affinity used to weight bait-first candidates. The affinity
// changes only the bait recorded for this catch, since the fish species is
// already locked by the bait-first roll.
func (s *Server) applyNaturalBaitAttribution(ctx context.Context, c *fishRollContext, key string) {
	if c == nil || s.tunableF("fish_ecology_enabled", 0) != 1 {
		return
	}
	h := speciesNaturalHistory[key]
	if h.confidence == 0 {
		return
	}
	if c.baitScores == nil {
		c.baitScores = make(map[string]baitScores)
	}
	scores := c.baitScores[key]
	baseByBait := make(map[string]float64, len(scores.ids))
	for i, id := range scores.ids {
		if i < len(scores.weights) {
			baseByBait[id] = scores.weights[i]
		}
	}
	ids := scores.ids
	if len(ids) == 0 {
		ids = scores.eligible
		if ids == nil {
			ids = c.baits
		}
	}
	weightedIDs := make([]string, 0, len(ids))
	weightedScores := make([]float64, 0, len(ids))
	for _, id := range ids {
		if id == "" || scores.eligible != nil && !slices.Contains(scores.eligible, id) {
			continue
		}
		b, ok := s.cachedBaitDefinition(ctx, *c, id)
		if !ok {
			continue
		}
		base := baseByBait[id]
		if base <= 0 {
			base = 1
		}
		weightedIDs = append(weightedIDs, id)
		weightedScores = append(weightedScores, base*h.foodAffinity(naturalHookFood(b)))
	}
	if len(weightedIDs) > 0 {
		c.baitScores[key] = baitScores{ids: weightedIDs, weights: weightedScores, eligible: scores.eligible}
	}
}

// 用真实配方的原料占比微调已有的窝料加成。窝效底数、商品先验和
// 掠食鱼冻结仍由原规则决定。食谱不会把空载体变成鱼饵。
func naturalGroundbaitScale(p fishEcologyProfile, diet map[string]float64) float64 {
	h := speciesNaturalHistory[p.FishKey]
	if h.confidence == 0 || p.Source != builtInEcologySource {
		return 1
	}
	sum, total := 0.0, 0.0
	for _, family := range groundbaitFamilies {
		w := diet[family]
		if w <= 0 {
			continue
		}
		score := 1.0 // 成分不明确的煮饵沿用原配方评分。
		switch family {
		case "plant":
			score = max(h.foodAffinity("plant"), .5+.5*h.foodAffinity("detritus"))
			if slices.Contains(h.food, "plankton") {
				// 粉末可以引起少量滤食兴趣，整粒植物饵与浮游生物仍有区别。
				score = max(score, 1)
			}
		case "worm":
			score = h.foodAffinity("invert")
		case "crustacean":
			score = max(h.foodAffinity("invert"), h.foodAffinity("shell"))
		case "fish":
			score = h.foodAffinity("fish")
		}
		sum += w * score
		total += w
	}
	if total <= 0 {
		return 1
	}
	return sum / total
}
