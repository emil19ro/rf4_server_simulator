// Package paint 是「鱼群画笔 / 水域画笔」编辑器的自包含实现。
//
// 本包不依赖 rf4server、不碰数据库、不读 tunables：只定义领域类型、纯算法、
// 编辑器服务与 HTTP handler。服务端原生代码只需实现 Deps 接口并注册路由，
// 以及把 store 的旧类型别名到本包类型即可。
package paint

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// 活动区口径开关（tunable fish_paint_activity_source）：
//   - auto（默认，PR-1~PR-3 兼容期）：涂格优先、深度带回落，老库行为零变化；
//   - band：只看深度带，涂格视为旧口径残留；PR-3 末尾回填数据后切过去验证，
//     PR-4 删掉 auto 分支与旧列后只留 band 语义。
//
// 字段不序列化、不落库，只由 store 读 fish_paint 时按 tunable 赋值，供 WeightAt 分支。
const (
	ActivitySourceAuto = "auto"
	ActivitySourceBand = "band"

	// FishPaintActivitySourceKey 是开关对应的 tunable key。
	FishPaintActivitySourceKey = "fish_paint_activity_source"
)

// FishPaint 是一条鱼在某水域的画笔配置。
// mode: global 全域 / deep 深水 / area 区域涂色。
// cells 为 8 米细格的 [][3] 元组：{gx, gz, weight}。
type FishPaint struct {
	Loc         string   `json:"loc"`
	FishKey     string   `json:"fish_key"`
	Mode        string   `json:"mode"`
	Weight      int      `json:"weight"`
	Color       string   `json:"color"`
	DeepMinM    float64  `json:"deep_min_m"`
	Cells       [][3]int `json:"cells,omitempty"`
	Enabled     bool     `json:"enabled"`
	UpdatedTs   float64  `json:"updated_ts,omitempty"`
	UpdatedBy   string   `json:"updated_by,omitempty"`
	Group       string   `json:"group"`                 // 同组鱼共用涂色格与热点区；空=独立
	ZoneEnabled bool     `json:"zone_enabled"`          // 每条鱼热点区总开关；关掉后不参与聚团
	ZoneMode    string   `json:"zone_mode,omitempty"`   // 旧字段，保留兼容，不再参与排布
	Points      [][2]int `json:"zone_points,omitempty"` // 每条鱼自身的证据点位（纯视觉）
	// ZoneCells 是手涂热点格 [gx,gz]。区域鱼必须落在自己的活动区内，
	// 全域鱼落在已涂水域格内；热点不得覆盖整块活动区（见 ValidateHotspot）。
	ZoneCells [][2]int `json:"zone_cells,omitempty"`

	// ===== 以下为本 PR 新增字段：只声明与提供纯计算方法，当前无任何调用方 =====
	// 四个隐形列不带 omitempty：导出整图时即使为空也必须写出 []/0，让导入侧
	// UnmarshalJSON 能按「键出现与否」区分「明确清空」与「老包没有这列」。
	// 老包（v1）无这些键 → Provided=false → 回填旧值保护历史数据；新包有键
	// （含空数组/0）→ Provided=true → 尊重包的清空意图。见 UnmarshalJSON。
	// FixedPoints 是这条鱼自己的热点几何：圆心 X/Z、半径 Radius、形状 Shape 与休眠 Dormant。
	FixedPoints []FixedPoint `json:"zone_fixed_points"`
	// SharedPoints 是同科其它鱼同步过来的临时热点；水深带/权重/自身几何不跨鱼复制。
	SharedPoints []FixedPoint `json:"zone_shared_points"`
	// DepthBands 是这条鱼适合的水深区间 [[min,max],...]（米，闭区间，可多段）。
	DepthBands [][2]float64 `json:"zone_depth_bands"`
	// PrefDepth 是这条鱼在这张图上的最爱水深（米）；0 = 未设置。
	PrefDepth float64 `json:"zone_pref_depth"`

	// ActivitySource 是当前活动区口径开关，json:"-" 不序列化、不落库，
	// 由 store 读 fish_paint 时按 tunable fish_paint_activity_source 赋值；
	// 空串等价于 auto。WeightAt 据此决定走涂格优先回落还是只看深度带。
	ActivitySource string `json:"-"`
	// 四个 Provided 标记本次请求是否显式携带了对应字段（即使为空数组/0）。
	// json:"-" 不序列化。见 FishPaint.UnmarshalJSON：整行保存 decode 时按 key
	// 出现与否置位；store 的 reconcileInvisibleCols 只回填「未携带」的列，
	// 显式带空数组/0 就是「清空」意图，不能被库内旧值顶回来。
	// 老前端不携带这些 key 时保持 false，仍走回填保护历史数据。
	FixedPointsProvided  bool `json:"-"`
	SharedPointsProvided bool `json:"-"`
	DepthBandsProvided   bool `json:"-"`
	PrefDepthProvided    bool `json:"-"`
}

// UnmarshalJSON 在常规解析之外记录四个「隐形列」是否出现在本请求的 JSON 里。
// 空数组是合法的「删空所有热点/深度带」意图，不能因为 len==0 被 store 回填；
// 而老前端整行保存不带这些键时仍要回填保护（见 reconcileInvisibleCols）。
// 一次覆盖四列，避免修了固定点又冒出「深度带被回填」的第四条。
// alias 类型避免递归；FixedPoint 自身的 UnmarshalJSON 仍会正常调用。
func (p *FishPaint) UnmarshalJSON(data []byte) error {
	type plain FishPaint
	var out plain
	if err := json.Unmarshal(data, &out); err != nil {
		return err
	}
	*p = FishPaint(out)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	_, p.FixedPointsProvided = fields["zone_fixed_points"]
	_, p.SharedPointsProvided = fields["zone_shared_points"]
	_, p.DepthBandsProvided = fields["zone_depth_bands"]
	_, p.PrefDepthProvided = fields["zone_pref_depth"]
	return nil
}

// FixedPoint 是一个固定点（热点区的代表落点），同时承载热点几何。
// Active 表示「现在是否生效」——热点开关打开、未休眠且半径有效时为真。
type FixedPoint struct {
	GX     int    `json:"gx"`
	GZ     int    `json:"gz"`
	Active bool   `json:"active"`
	Source string `json:"source,omitempty"`
	// Radius 是热点半径（米，0=未设，按钓法规则现算）。路亚方块用它当该点的半宽。
	Radius float64 `json:"radius,omitempty"`
	// Shape 是该点位自己的形状：lure=路亚方块，round=圆。
	// 空串由 area.go 的几何函数按圆处理；需要路亚方块语义时，调用方必须
	// 按鱼的钓法/食性显式解析为 lure 后再调用，几何函数不依赖鱼种上下文。
	Shape string `json:"shape,omitempty"`
	// X/Z 是点的真实世界坐标（米，带小数）；GX/GZ 是派生值（floor(X/8)）。
	// 不用 omitempty：0 是合法世界坐标，省掉会让读取方拿到 undefined 误回退格中心。
	X float64 `json:"x"`
	Z float64 `json:"z"`
	// XPresent/ZPresent 记录原始 JSON 里是否带 x/z 字段，仅用于区分
	// 「显式写的 0」与「旧数据缺坐标」。不参与序列化、不落库。
	XPresent bool `json:"-"`
	ZPresent bool `json:"-"`
	// PX/PZ 是算出这个落饵点的玩家站位（世界米），缺省时省略。
	PX float64 `json:"px,omitempty"`
	PZ float64 `json:"pz,omitempty"`
	// Hidden 只在编辑器里隐藏这个热点，不影响服务端判鱼。
	Hidden bool `json:"hidden,omitempty"`
	// Dormant 是热点休眠开关：休眠的热点不参与聚团。
	Dormant bool `json:"dormant,omitempty"`
}

// UnmarshalJSON 在常规解析之外记录 x/z 字段是否出现：0 是合法坐标，
// 必须能区分「显式写了 0」与「旧数据压根没有 x/z」。别名类型避免递归调用本方法。
func (fp *FixedPoint) UnmarshalJSON(data []byte) error {
	type plain FixedPoint
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*fp = FixedPoint(p)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	_, fp.XPresent = fields["x"]
	_, fp.ZPresent = fields["z"]
	return nil
}

// GlobalZonePoints 是全域鱼共享的通用点位；与区域鱼专属点位分表存储。
type GlobalZonePoints struct {
	Loc       string   `json:"loc"`
	ZoneMode  string   `json:"zone_mode"`
	Points    [][2]int `json:"zone_points"`
	UpdatedTs float64  `json:"updated_ts,omitempty"`
	UpdatedBy string   `json:"updated_by,omitempty"`
}

// FishBoost 是随鱼群配置导出的单鱼热点倍率。
type FishBoost struct {
	Boost  float64 `json:"boost"`
	Source string  `json:"source,omitempty"`
}

// ZoneConfigItem 是活跃区模式/固定点位的即时写入项；只改 fish_paint 的
// zone_mode 与 zone_points_json 两列，不碰涂色、权重、分组等其它字段。
// Mode 为空按 area 处理，便于旧调用方继续校验固定点位数量。
type ZoneConfigItem struct {
	FishKey    string   `json:"fish_key"`
	Mode       string   `json:"mode,omitempty"`
	ZoneMode   string   `json:"zone_mode"`
	ZonePoints [][2]int `json:"zone_points"`
}

// FishPaintCell 判鱼侧使用的格子项。
type FishPaintCell struct {
	GX, GZ int
	Weight int
}

// WaterCell 是画笔页手动标出的一个 8m 水域细格。
// Kind: river / sea / pond / dead；Depth 0~255 与编辑器 alpha 对应。
type WaterCell struct {
	GX    int    `json:"gx"`
	GZ    int    `json:"gz"`
	Kind  string `json:"kind"`
	Depth int    `json:"depth"`
}

// FishActiveZone 是一条鱼在某水域的临时活跃区快照。
type FishActiveZone struct {
	Loc        string   `json:"loc"`
	FishKey    string   `json:"fish_key"`
	Mode       string   `json:"mode"`
	TempWeight float64  `json:"temp_weight"`
	Cells      [][2]int `json:"cells,omitempty"`
	Epoch      int64    `json:"epoch"`
	ResetTs    int64    `json:"reset_ts"`
	UpdatedTs  int64    `json:"updated_ts"`
	Manual     bool     `json:"manual"`
	Side       int      `json:"side"`
	Centers    [][2]int `json:"centers,omitempty"`
}

// 活跃区模式。
const (
	ZoneModeRandom = "random"
	ZoneModeFixed  = "fixed"
	ZoneModeMixed  = "mixed"
)

// 细格与护栏常量。前端 paint.js 的 CELL/CELL_ABS_MAX 与本值同源。
const (
	CellM          = 8.0
	FishCellAbsMax = 8192
	// FishWorldAbsMaxM 是 FixedPoint.X/Z 的世界坐标上限（米）。
	// 8192 是格坐标上限（见 FishCellAbsMax），米数必须乘 CellM，不能混用。
	FishWorldAbsMaxM = float64(FishCellAbsMax) * CellM
	ZoneCellM        = 8.0
	ZoneSide         = 3
	ZoneDays         = int64(3)
)

const (
	MaxCells = 20000
	// MaxHotspots 防误粘贴/恶意请求打满单连接库：与格子数上限同族，
	// 只约束一次写入的固定点数量，不影响人工在宿主半径内逐个输入。
	// 999 是审核收紧后的口径（原 2000）：三处引用（handler/service/Validate）同判自动生效。
	MaxHotspots = 999
	// PaintWeightCap 是画笔页基础权重输入框与格子权重的统一上限（2026-12-02 拍板）。
	// 仍保留 AbsMaxWeight 作为结构体反序列化的粗安全网，业务写入以本上限为准。
	PaintWeightCap = 199
	AbsMaxWeight   = 5000
	FixedMinPoints = 5
)

// NormalizeZoneMode 把任意输入收敛为三种合法模式之一。
func NormalizeZoneMode(v string) string {
	switch strings.TrimSpace(v) {
	case ZoneModeFixed, ZoneModeMixed:
		return strings.TrimSpace(v)
	default:
		return ZoneModeRandom
	}
}

// Validate 校验画笔配置结构，并就地归一化空白值与水深缺省值。
func (p *FishPaint) Validate() error {
	p.Loc = strings.TrimSpace(p.Loc)
	p.FishKey = strings.TrimSpace(p.FishKey)
	p.Group = strings.TrimSpace(p.Group)
	if len([]rune(p.Group)) > 32 {
		return fmt.Errorf("分组名不能超过 32 字")
	}
	// zone_mode 是旧字段：生态化后热点区只按手涂格生效，模式不再参与排布；
	// 保留取值兼容旧数据，但不再校验 random/fixed/mixed，也不再卡点位数。
	p.ZoneMode = strings.TrimSpace(p.ZoneMode)
	if p.ZoneMode == "" {
		p.ZoneMode = ZoneModeRandom
	}
	// 证据点位为纯视觉标记，只校验坐标范围，不校验数量。
	for _, pt := range p.Points {
		if pt[0] < -FishCellAbsMax || pt[0] > FishCellAbsMax || pt[1] < -FishCellAbsMax || pt[1] > FishCellAbsMax {
			return fmt.Errorf("证据点位坐标超出合理范围（±%d）", FishCellAbsMax)
		}
	}
	if p.Loc == "" || p.FishKey == "" {
		return fmt.Errorf("水域和鱼种不能为空")
	}
	switch p.Mode {
	case "global", "deep", "area":
	default:
		return fmt.Errorf("分布模式只能是 global、deep 或 area")
	}
	if p.Weight < 1 || p.Weight > AbsMaxWeight {
		return fmt.Errorf("权重需在 1–%d 之间", AbsMaxWeight)
	}
	if p.DeepMinM <= 0 || p.DeepMinM > 500 {
		p.DeepMinM = 8
	}
	if len(p.Color) > 32 {
		return fmt.Errorf("颜色值过长")
	}
	// 区域鱼的活动区有两种来源：老库涂格 / 新库深度带。只要有一种就算配置了活动区。
	// 兼容分支 PR-4 删除后，这里只保留深度带一种来源。
	if p.Mode == "area" && len(p.Cells) == 0 && len(p.DepthBands) == 0 {
		return fmt.Errorf("区域模式至少要涂一个格子或配置水深活动带")
	}
	if len(p.Cells) > MaxCells {
		return fmt.Errorf("格子数超过上限 %d", MaxCells)
	}
	for _, c := range p.Cells {
		if c[2] < 1 || c[2] > AbsMaxWeight {
			return fmt.Errorf("格子权重需在 1–%d 之间", AbsMaxWeight)
		}
	}
	// 固定点校验前先归一：现网库有历史脏点（少数点缺 x/z），归一会把它们回推成
	// 合法世界坐标；不先归一会让「读→存」把历史数据误判为超范围而拒绝保存。
	// NormalizeFixedPoints 幂等，store 两条写路径已在 Validate 前调用，这里重复无副作用。
	p.NormalizeFixedPoints()
	if err := p.ValidateFixedPoints(); err != nil {
		return err
	}
	return p.ValidateHotspot()
}

// NormalizeCells 把 cells 归一：相同 gx,gz 取最后一条（后涂覆盖），按首次出现顺序稳定输出。
func (p *FishPaint) NormalizeCells() {
	last := make(map[[2]int][3]int, len(p.Cells))
	order := make([][2]int, 0, len(p.Cells))
	for _, c := range p.Cells {
		k := [2]int{c[0], c[1]}
		if _, ok := last[k]; !ok {
			order = append(order, k)
		}
		last[k] = c
	}
	out := make([][3]int, 0, len(order))
	for _, k := range order {
		if c, ok := last[k]; ok {
			out = append(out, c)
		}
	}
	p.Cells = out
}

// NormalizePoints 去重固定点位，保持标注顺序。
func (p *FishPaint) NormalizePoints() {
	p.Points = DedupPoints(p.Points)
}

// NormalizeZoneCells 去重热点格，保持涂色顺序。
func (p *FishPaint) NormalizeZoneCells() {
	p.ZoneCells = DedupPoints(p.ZoneCells)
}

// ValidateHotspot 校验手涂热点：有 Cells 的区域鱼，热点必须全部落在自己的活动区格内，
// 且不得覆盖整块活动区（至少留 1 格）；只有深度带的区域鱼没有 Cells 可对照，
// 跳过这两条基于 Cells 的检查；全域鱼/深水鱼的热点格数只受上限约束
// （水域归属由写入方结合水域标记校验）。空热点视为关闭，合法。
func (p FishPaint) ValidateHotspot() error {
	if len(p.ZoneCells) > MaxCells {
		return fmt.Errorf("热点格数超过上限 %d", MaxCells)
	}
	for _, c := range p.ZoneCells {
		if c[0] < -FishCellAbsMax || c[0] > FishCellAbsMax || c[1] < -FishCellAbsMax || c[1] > FishCellAbsMax {
			return fmt.Errorf("热点格坐标超出合理范围（±%d）", FishCellAbsMax)
		}
	}
	// 仅深度带的区域鱼没有 Cells 可对照：活动区由水深带表达，跳过下面两条
	// 基于 Cells 的检查；坐标上限检查对所有鱼仍然生效。
	if p.Mode == "area" && len(p.ZoneCells) > 0 && len(p.Cells) > 0 {
		activity := map[[2]int]struct{}{}
		for _, c := range p.Cells {
			activity[[2]int{c[0], c[1]}] = struct{}{}
		}
		for _, zc := range p.ZoneCells {
			if _, ok := activity[zc]; !ok {
				return fmt.Errorf("区域鱼热点必须落在自己的活动区内（%d,%d 不在活动区）", zc[0], zc[1])
			}
		}
		if len(p.ZoneCells) >= len(p.Cells) {
			return fmt.Errorf("热点不得覆盖整块活动区，至少要留 1 格活动区在热点之外")
		}
	}
	return nil
}

// CellsJSON / PointsJSON 供落库使用。
func (p FishPaint) CellsJSON() string {
	if len(p.Cells) == 0 {
		return ""
	}
	b, _ := json.Marshal(p.Cells)
	return string(b)
}

func (p FishPaint) PointsJSON() string {
	if len(p.Points) == 0 {
		return ""
	}
	b, _ := json.Marshal(p.Points)
	return string(b)
}

// ZoneCellsJSON 供落库使用。
func (p FishPaint) ZoneCellsJSON() string {
	if len(p.ZoneCells) == 0 {
		return ""
	}
	b, _ := json.Marshal(p.ZoneCells)
	return string(b)
}

// Normalize 归一化全域鱼通用点位：模式空白回退 random，点位去重保序。
func (g *GlobalZonePoints) Normalize() {
	g.Loc = strings.TrimSpace(g.Loc)
	g.ZoneMode = NormalizeZoneMode(g.ZoneMode)
	g.UpdatedBy = strings.TrimSpace(g.UpdatedBy)
	seen := map[[2]int]struct{}{}
	out := make([][2]int, 0, len(g.Points))
	for _, pt := range g.Points {
		k := [2]int{pt[0], pt[1]}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	g.Points = out
}

// Validate 校验全域鱼通用点位；固定/混合的点位数量与区域鱼同一把尺。
func (g *GlobalZonePoints) Validate() error {
	g.Normalize()
	if g.Loc == "" {
		return fmt.Errorf("水域不能为空")
	}
	if g.ZoneMode == ZoneModeFixed && len(g.Points) < FixedMinPoints {
		return fmt.Errorf("固定模式至少标注 %d 个通用点位", FixedMinPoints)
	}
	if g.ZoneMode == ZoneModeMixed && len(g.Points) == 0 {
		return fmt.Errorf("固定+随机模式至少标注 1 个通用点位")
	}
	for _, pt := range g.Points {
		if pt[0] < -FishCellAbsMax || pt[0] > FishCellAbsMax || pt[1] < -FishCellAbsMax || pt[1] > FishCellAbsMax {
			return fmt.Errorf("通用点位坐标超出合理范围（±%d）", FishCellAbsMax)
		}
	}
	return nil
}

func (g GlobalZonePoints) PointsJSON() string {
	if len(g.Points) == 0 {
		return ""
	}
	b, _ := json.Marshal(g.Points)
	return string(b)
}

// ===== 以下为本 PR 新增的热点/水深计算方法：纯新增，当前无调用方 =====

// NormalizeFixedPoints 补齐旧数据缺失的世界坐标并归一化热点几何（精度/夹取/派生格号等）。
// 只归一、不删点；去重由 DedupFixedPoints 单独负责。
func (p *FishPaint) NormalizeFixedPoints() {
	if len(p.FixedPoints) == 0 {
		return
	}
	out := make([]FixedPoint, 0, len(p.FixedPoints))
	for _, fp := range p.FixedPoints {
		// 只在字段确实缺失时逐轴回推，0 是合法坐标不能被搬走。
		if !fp.XPresent && fp.X == 0 {
			fp.X = (float64(fp.GX) + 0.5) * CellM
		}
		if !fp.ZPresent && fp.Z == 0 {
			fp.Z = (float64(fp.GZ) + 0.5) * CellM
		}
		fp.X = roundCoord(fp.X)
		fp.Z = roundCoord(fp.Z)
		// X/Z 是世界米数，上限是格上限 × CellM，不能直接用 FishCellAbsMax 夹取。
		fp.X = math.Max(-FishWorldAbsMaxM, math.Min(FishWorldAbsMaxM, fp.X))
		fp.Z = math.Max(-FishWorldAbsMaxM, math.Min(FishWorldAbsMaxM, fp.Z))
		fp.GX = int(math.Floor(fp.X / CellM))
		fp.GZ = int(math.Floor(fp.Z / CellM))
		fp.Source = strings.TrimSpace(fp.Source)
		switch fp.Shape {
		case "lure", "round":
		default:
			fp.Shape = ""
		}
		if fp.Radius < 0 {
			fp.Radius = 0
		}
		// 半径上限按地图半宽在 Service 写入链注入（Deps.MapHalfWidthM）；
		// store 读/写侧没有 loc 上下文，只做非负与精度归一，不再硬夹固定米数
		// （大图 ladoga_02 半宽 1500、海图 2695，固定 200 会误夹合法热点）。
		fp.Radius = roundCoord(fp.Radius)
		out = append(out, fp)
	}
	p.FixedPoints = out
}

// FixedPointGeomKey 是热点的几何/来源键：保存时 Active 会被重算、休眠/隐藏也会变，
// 保留历史重复名额时不能带这些易变状态。
func FixedPointGeomKey(fp FixedPoint) string {
	return fmt.Sprintf("%.1f/%.1f/%.1f/%s/%s",
		roundCoord(fp.X), roundCoord(fp.Z), roundCoord(fp.Radius), fp.Shape, fp.Source)
}

// FixedPointDedupKey 是热点去重键：只认几何/状态完全一样的点，
// 同坐标但半径或形状不同的两个点是两个独立热点。
func FixedPointDedupKey(fp FixedPoint) string {
	return fmt.Sprintf("%s/%.1f/%.1f/%t/%t/%t",
		FixedPointGeomKey(fp), fp.PX, fp.PZ, fp.Active, fp.Hidden, fp.Dormant)
}

// DedupFixedPoints 去掉完全相同的重复点，只保留第一个。
// preserve 可选：为库里已经存在的重复点保留原有名额。当前无调用方。
func (p *FishPaint) DedupFixedPoints(preserve ...map[string]int) {
	if len(p.FixedPoints) == 0 {
		return
	}
	var quota map[string]int
	if len(preserve) > 0 {
		quota = preserve[0]
	}
	seen := map[string]int{}
	out := make([]FixedPoint, 0, len(p.FixedPoints))
	for _, fp := range p.FixedPoints {
		k := FixedPointDedupKey(fp)
		allow := 1
		if n, ok := quota[FixedPointGeomKey(fp)]; ok && n > allow {
			allow = n
		}
		if seen[k] >= allow {
			continue
		}
		seen[k]++
		out = append(out, fp)
	}
	p.FixedPoints = out
}

// FixedPointsJSON 供落库使用；空返回 "[]" 以便读侧区分「没存过」与「明确为空」。
func (p FishPaint) FixedPointsJSON() string {
	if len(p.FixedPoints) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(p.FixedPoints)
	return string(b)
}

// SharedPointsJSON 供落库使用；同科临时热点整体替换，空返回 "[]"。
func (p FishPaint) SharedPointsJSON() string {
	if len(p.SharedPoints) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(p.SharedPoints)
	return string(b)
}

// EffectiveHotspots 返回本鱼实际生效的全部热点几何：自身热点 + 同科临时热点。
// 重复几何只保留一份；半径<=0 或休眠的点不算生效。当前无调用方。
func (p FishPaint) EffectiveHotspots() []FixedPoint {
	all := make([]FixedPoint, 0, len(p.FixedPoints)+len(p.SharedPoints))
	seen := make(map[string]bool, cap(all))
	add := func(fp FixedPoint) {
		if fp.Radius <= 0 || fp.Dormant {
			return
		}
		k := strconv.FormatFloat(roundCoord(fp.X), 'f', 1, 64) + "," +
			strconv.FormatFloat(roundCoord(fp.Z), 'f', 1, 64) + "," +
			strconv.FormatFloat(roundCoord(fp.Radius), 'f', 1, 64) + "," + fp.Shape
		if seen[k] {
			return
		}
		seen[k] = true
		all = append(all, fp)
	}
	for _, fp := range p.FixedPoints {
		add(fp)
	}
	for _, fp := range p.SharedPoints {
		add(fp)
	}
	return all
}

func roundCoord(v float64) float64 { return math.Round(v*10) / 10 }

// NormalizeSharedPoints 归一化同科临时热点：坐标/半径精度与自身热点一致，
// Source 统一标记为 group_shared。只归一、不删点。
func (p *FishPaint) NormalizeSharedPoints() {
	if len(p.SharedPoints) == 0 {
		p.SharedPoints = nil
		return
	}
	out := make([]FixedPoint, 0, len(p.SharedPoints))
	for _, fp := range p.SharedPoints {
		if !fp.XPresent && fp.X == 0 {
			fp.X = (float64(fp.GX) + 0.5) * CellM
		}
		if !fp.ZPresent && fp.Z == 0 {
			fp.Z = (float64(fp.GZ) + 0.5) * CellM
		}
		fp.X = roundCoord(fp.X)
		fp.Z = roundCoord(fp.Z)
		// 同 NormalizeFixedPoints：世界坐标按米夹取，不能拿格上限当米数。
		fp.X = math.Max(-FishWorldAbsMaxM, math.Min(FishWorldAbsMaxM, fp.X))
		fp.Z = math.Max(-FishWorldAbsMaxM, math.Min(FishWorldAbsMaxM, fp.Z))
		fp.GX = int(math.Floor(fp.X / CellM))
		fp.GZ = int(math.Floor(fp.Z / CellM))
		if fp.Radius < 0 {
			fp.Radius = 0
		}
		// 半径上限同 NormalizeFixedPoints：按地图半宽在 Service 写入链注入，
		// 这里只做非负与精度归一，不硬夹固定米数。
		fp.Radius = roundCoord(fp.Radius)
		if fp.Shape != "lure" && fp.Shape != "round" {
			fp.Shape = ""
		}
		fp.Source = "group_shared"
		out = append(out, fp)
	}
	p.SharedPoints = out
}

// DedupSharedPoints 同科临时热点写入前去重：完全相同的点只留一条，半径<=0 的点剔除。
// preserve 与 DedupFixedPoints 同口径。当前无调用方。
func (p *FishPaint) DedupSharedPoints(preserve ...map[string]int) {
	if len(p.SharedPoints) == 0 {
		return
	}
	var quota map[string]int
	if len(preserve) > 0 {
		quota = preserve[0]
	}
	out := make([]FixedPoint, 0, len(p.SharedPoints))
	seen := map[string]int{}
	for _, fp := range p.SharedPoints {
		if fp.Radius <= 0 {
			continue
		}
		k := FixedPointDedupKey(fp)
		allow := 1
		if n, ok := quota[FixedPointGeomKey(fp)]; ok && n > allow {
			allow = n
		}
		if seen[k] >= allow {
			continue
		}
		seen[k]++
		out = append(out, fp)
	}
	p.SharedPoints = out
}

// ValidateFixedPoints 校验固定点数量与坐标范围：X/Z 是权威世界坐标（米），GX/GZ 是派生格号。
// 只查派生物会把 X=1e9 这类脏数据放过，因此两者都要查。
func (p FishPaint) ValidateFixedPoints() error {
	if len(p.FixedPoints) > MaxHotspots {
		return fmt.Errorf("固定点数超过上限 %d", MaxHotspots)
	}
	for _, fp := range p.FixedPoints {
		if fp.X < -FishWorldAbsMaxM || fp.X > FishWorldAbsMaxM ||
			fp.Z < -FishWorldAbsMaxM || fp.Z > FishWorldAbsMaxM {
			return fmt.Errorf("固定点世界坐标超出合理范围（±%.0f 米）", FishWorldAbsMaxM)
		}
		if fp.GX < -FishCellAbsMax || fp.GX > FishCellAbsMax || fp.GZ < -FishCellAbsMax || fp.GZ > FishCellAbsMax {
			return fmt.Errorf("固定点格坐标超出合理范围（±%d）", FishCellAbsMax)
		}
	}
	return nil
}

// NormalizeDepthBands 去掉非法/反向区间，按 min 排序并合并重叠段；数值四舍五入到厘米。
func (p *FishPaint) NormalizeDepthBands() {
	if len(p.DepthBands) == 0 {
		p.DepthBands = nil
		return
	}
	type span struct{ lo, hi float64 }
	spans := make([]span, 0, len(p.DepthBands))
	for _, b := range p.DepthBands {
		lo, hi := b[0], b[1]
		if lo > hi {
			lo, hi = hi, lo
		}
		if hi <= 0 || lo > 500 {
			continue
		}
		if lo < 0 {
			lo = 0
		}
		if hi > 500 {
			hi = 500
		}
		lo, hi = roundDepth(lo), roundDepth(hi)
		if hi-lo < 0.01 {
			continue
		}
		spans = append(spans, span{lo, hi})
	}
	if len(spans) == 0 {
		p.DepthBands = nil
		return
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })
	out := make([][2]float64, 0, len(spans))
	for _, s := range spans {
		if n := len(out); n > 0 && s.lo <= out[n-1][1]+0.005 {
			if s.hi > out[n-1][1] {
				out[n-1][1] = s.hi
			}
			continue
		}
		out = append(out, [2]float64{s.lo, s.hi})
	}
	p.DepthBands = out
}

// roundDepth 把米数四舍五入到厘米。
func roundDepth(v float64) float64 {
	return math.Round(v*100) / 100
}

// DepthBandsJSON 供落库使用；空返回 "[]"。
func (p FishPaint) DepthBandsJSON() string {
	if len(p.DepthBands) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(p.DepthBands)
	return string(b)
}

// NormalizePrefDepth 把最爱水深夹到 0~500 米并四舍五入到厘米；0 = 未设置。
func (p *FishPaint) NormalizePrefDepth() {
	if p.PrefDepth < 0 {
		p.PrefDepth = 0
	}
	if p.PrefDepth > 500 {
		p.PrefDepth = 500
	}
	p.PrefDepth = roundDepth(p.PrefDepth)
}

// InDepthBand 判断某个水深（米，浮点）是否在这条鱼的活动带内；无带 = 不限制。
// 深度带边界是厘米精度的浮点（如 0.05~5.0），必须直接按浮点比较，
// 不能取整——否则 bream/c_barbel 这类浅水带鱼在浅水处会被误判为带外。
// 反向区间交换两端后比较，避免历史脏数据整段失效；与判鱼 WeightAt 同口径。
func (p FishPaint) InDepthBand(depthM float64) bool {
	if len(p.DepthBands) == 0 {
		return true
	}
	for _, b := range p.DepthBands {
		lo, hi := b[0], b[1]
		if lo > hi {
			lo, hi = hi, lo
		}
		if depthM >= lo && depthM <= hi {
			return true
		}
	}
	return false
}
