package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	baitfirst "rf4server/internal/ecology/baitfirst"
	"rf4server/internal/ecology/paint"
)

// 鱼群画笔的领域类型、校验与活跃区算法全部封装在 rf4server/internal/ecology/paint。
// 这里只保留 SQLite 读写，类型用别名保持旧调用方源码兼容。
type FishPaint = paint.FishPaint

type FishPaintCell = paint.FishPaintCell

type FishBoost = paint.FishBoost

type FishZoneConfigItem = paint.ZoneConfigItem

const (
	FishZoneModeRandom = paint.ZoneModeRandom
	FishZoneModeFixed  = paint.ZoneModeFixed
	FishZoneModeMixed  = paint.ZoneModeMixed
)

func normalizeFishZoneMode(v string) string { return paint.NormalizeZoneMode(v) }

// activitySource 读活动区口径开关（tunable fish_paint_activity_source）：
// 只有显式 band 才走纯深度带口径，其它（缺失/auto/非法）一律 auto。
// 读路径每行用它给 p.ActivitySource 赋值，WeightAt 据此分支。
func (d *DB) activitySource(ctx context.Context) string {
	raw, ok, err := d.TunableGet(ctx, paint.FishPaintActivitySourceKey)
	if err == nil && ok && strings.TrimSpace(raw) == paint.ActivitySourceBand {
		return paint.ActivitySourceBand
	}
	return paint.ActivitySourceAuto
}

// decodeFixedPoints 反序列化一列固定点 JSON，并按写侧同口径归一：
// 历史点缺 x/z 时依据 GX/GZ 回推格心、夹取坐标，避免读侧拿到 undefined 坐标
// 导致固定点「读得到却命不中」。shared=true 用同科临时点的归一函数（会重写 Source）。
func decodeFixedPoints(raw string, shared bool) []paint.FixedPoint {
	if raw == "" || raw == "[]" {
		return nil
	}
	var pts []paint.FixedPoint
	if err := json.Unmarshal([]byte(raw), &pts); err != nil || len(pts) == 0 {
		return nil
	}
	p := paint.FishPaint{}
	if shared {
		p.SharedPoints = pts
		p.NormalizeSharedPoints()
		return p.SharedPoints
	}
	p.FixedPoints = pts
	p.NormalizeFixedPoints()
	return p.FixedPoints
}

// FishPaintWeightLimit 返回该水域修复权重表中的最大预设值，仅作数据参考：
// 2026-12-02 起画笔写入上限统一为 paint.PaintWeightCap（199），预设只决定新配置初值。
func (d *DB) FishPaintWeightLimit(ctx context.Context, loc string) int {
	var w int
	if err := d.SQL.QueryRowContext(ctx, `SELECT MAX(weight) FROM brush_weight_preset WHERE loc=?`, loc).Scan(&w); err == nil && w > 0 {
		return w
	}
	if err := d.SQL.QueryRowContext(ctx, `SELECT MAX(weight) FROM brush_weight_preset`).Scan(&w); err == nil && w > 0 {
		return w
	}
	return 100
}

// FishPaintPresetWeight 返回修复过的权重表里该鱼在该水域的预设权重（新配置初值）。
// 找不到返回 ok=false，调用方按上限中位兜底。
func (d *DB) FishPaintPresetWeight(ctx context.Context, loc, fishKey string) (int, bool) {
	var w int
	if err := d.SQL.QueryRowContext(ctx,
		`SELECT CAST(ROUND(weight) AS INTEGER) FROM brush_weight_preset WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&w); err == nil && w > 0 {
		return w, true
	}
	return 0, false
}

// FishPaintPresets 返回该水域全部预设权重，供后台前端给新配置取初值。
func (d *DB) FishPaintPresets(ctx context.Context, loc string) map[string]int {
	out := map[string]int{}
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT fish_key, CAST(ROUND(weight) AS INTEGER) FROM brush_weight_preset WHERE loc=?`, loc)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var w int
		if rows.Scan(&k, &w) == nil {
			out[k] = w
		}
	}
	return out
}

// ListFishPaint 按水域取全部画笔配置。
// 读整行（含固定点/共享点/偏爱水深）：老前端与窄写入口都看不到这三列，
// 若 SELECT 漏列，读侧会把库内几何当成空，写回时被 reconcileInvisibleCols 抹掉。
func (d *DB) ListFishPaint(ctx context.Context, loc string) ([]FishPaint, error) {
	// 必须在打开 rows 之前读 tunable：单连接库上 rows 会占住唯一连接，
	// 之后再 TunableGet 会与之互等死锁。
	source := d.activitySource(ctx)
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT loc,fish_key,mode,weight,color,deep_min_m,cells_json,enabled,updated_ts,updated_by,group_name,zone_enabled,zone_mode,zone_points_json,zone_cells_json,zone_depth_bands_json,zone_fixed_points_json,zone_shared_points_json,zone_pref_depth
		   FROM fish_paint WHERE loc=? ORDER BY fish_key`, loc)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FishPaint
	for rows.Next() {
		var p FishPaint
		var cells, points, zoneMode, zoneCells, bands, fixed, shared string
		var enabled, zoneEnabled int
		if err := rows.Scan(&p.Loc, &p.FishKey, &p.Mode, &p.Weight, &p.Color, &p.DeepMinM,
			&cells, &enabled, &p.UpdatedTs, &p.UpdatedBy, &p.Group, &zoneEnabled, &zoneMode, &points, &zoneCells, &bands,
			&fixed, &shared, &p.PrefDepth); err != nil {
			return nil, err
		}
		p.ActivitySource = source
		p.Enabled = enabled != 0
		p.ZoneEnabled = zoneEnabled != 0
		if cells != "" {
			_ = json.Unmarshal([]byte(cells), &p.Cells)
		}
		p.ZoneMode = normalizeFishZoneMode(zoneMode)
		if points != "" {
			_ = json.Unmarshal([]byte(points), &p.Points)
		}
		if zoneCells != "" {
			_ = json.Unmarshal([]byte(zoneCells), &p.ZoneCells)
		}
		if bands != "" {
			_ = json.Unmarshal([]byte(bands), &p.DepthBands)
		}
		p.FixedPoints = decodeFixedPoints(fixed, false)
		p.SharedPoints = decodeFixedPoints(shared, true)
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListAllFishPaint 判鱼侧一次性加载所有水域（带缓存）。
// 与 ListFishPaint 读同样的整行，避免判鱼链拿不到库内固定点/偏爱水深。
func (d *DB) ListAllFishPaint(ctx context.Context) ([]FishPaint, error) {
	// 同 ListFishPaint：tunable 读取必须在 rows 打开前完成，避免单连接库死锁。
	source := d.activitySource(ctx)
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT loc,fish_key,mode,weight,color,deep_min_m,cells_json,enabled,updated_ts,updated_by,group_name,zone_enabled,zone_mode,zone_points_json,zone_cells_json,zone_depth_bands_json,zone_fixed_points_json,zone_shared_points_json,zone_pref_depth
		   FROM fish_paint WHERE enabled=1 ORDER BY loc,fish_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FishPaint
	for rows.Next() {
		var p FishPaint
		var cells, points, zoneMode, zoneCells, bands, fixed, shared string
		var enabled, zoneEnabled int
		if err := rows.Scan(&p.Loc, &p.FishKey, &p.Mode, &p.Weight, &p.Color, &p.DeepMinM,
			&cells, &enabled, &p.UpdatedTs, &p.UpdatedBy, &p.Group, &zoneEnabled, &zoneMode, &points, &zoneCells, &bands,
			&fixed, &shared, &p.PrefDepth); err != nil {
			return nil, err
		}
		p.ActivitySource = source
		p.Enabled = true
		p.ZoneEnabled = zoneEnabled != 0
		if cells != "" {
			_ = json.Unmarshal([]byte(cells), &p.Cells)
		}
		p.ZoneMode = normalizeFishZoneMode(zoneMode)
		if points != "" {
			_ = json.Unmarshal([]byte(points), &p.Points)
		}
		if zoneCells != "" {
			_ = json.Unmarshal([]byte(zoneCells), &p.ZoneCells)
		}
		if bands != "" {
			_ = json.Unmarshal([]byte(bands), &p.DepthBands)
		}
		p.FixedPoints = decodeFixedPoints(fixed, false)
		p.SharedPoints = decodeFixedPoints(shared, true)
		out = append(out, p)
	}
	return out, rows.Err()
}

// reconcileActivitySource 在 PR-1~PR-3 兼容期保护旧数据（PR-4 删除兼容分支）：
//   - 只有深度带 → 清涂格（新口径已明确切换）；
//   - 两列都有 → 读侧按涂格优先判定，写入侧不清任何一列；
//   - 涂格有、深度带空 → 读库回填深度带再写回；
//   - 两列都空 → 读库回填原活动区。
//
// 第二、三点不沿用早期「写涂格就清深度带」的互斥做法：PR-1~PR-3 前端仍是老版，
// 涂格保存是正常操作；一旦清掉深度带，这条鱼在后续阶段切到水深带口径后会永久
// 不出且无提示。两列并存没有歧义——WeightAt 已固定涂格优先，所以写入侧不必强制
// 清空，还要把库里已有深度带带回本次 upsert，否则同样会被写成 []。
// 第四点也是数据保护关键：老前端会原样回传空 cells、不带深度带，回填后 Validate
// 才能放行新库 area 鱼。互斥清理等 PR-3 前端切换后再恢复。
func (d *DB) reconcileActivitySource(ctx context.Context, p *FishPaint) {
	if d.activitySource(ctx) == paint.ActivitySourceBand {
		// band 口径：只看深度带，涂格是旧口径残留。有深度带就清涂格（互斥清理
		// 只在这个开关下走）；深度带空则先从库回填，回填到再清涂格。回填仍空的
		// 未迁移行保留涂格不清，避免把老库涂格态的鱼写成不出——那属 PR-4 风险闸门。
		if len(p.DepthBands) > 0 {
			p.Cells = nil
			return
		}
		// 显式带 zone_depth_bands 的请求（含空数组）是「清空」意图，不能被旧带顶回；
		// 老前端不携带该键时 Provided=false，仍按 band 口径回填保护未迁移行。
		if p.DepthBandsProvided {
			return
		}
		var oldBands string
		if err := d.SQL.QueryRowContext(ctx,
			`SELECT COALESCE(zone_depth_bands_json,'[]')
			   FROM fish_paint WHERE loc=? AND fish_key=?`, p.Loc, p.FishKey).Scan(&oldBands); err != nil {
			return
		}
		if oldBands != "" && oldBands != "[]" {
			_ = json.Unmarshal([]byte(oldBands), &p.DepthBands)
		}
		if len(p.DepthBands) > 0 {
			p.Cells = nil
		}
		return
	}
	// auto 口径（默认，兼容期）：两列并存不清理，缺列只回填，老库行为零变化。
	if len(p.Cells) == 0 && len(p.DepthBands) > 0 {
		p.Cells = nil
		return
	}
	if len(p.Cells) > 0 && len(p.DepthBands) > 0 {
		return
	}
	var oldCells, oldBands string
	if err := d.SQL.QueryRowContext(ctx,
		`SELECT COALESCE(cells_json,''), COALESCE(zone_depth_bands_json,'[]')
		   FROM fish_paint WHERE loc=? AND fish_key=?`, p.Loc, p.FishKey).Scan(&oldCells, &oldBands); err != nil {
		return
	}
	if len(p.Cells) == 0 && oldCells != "" {
		_ = json.Unmarshal([]byte(oldCells), &p.Cells)
	}
	if !p.DepthBandsProvided && len(p.DepthBands) == 0 && oldBands != "" && oldBands != "[]" {
		_ = json.Unmarshal([]byte(oldBands), &p.DepthBands)
	}
}

// reconcileInvisibleCols 回填老前端看不见的列（固定点/共享点/偏爱水深/深度带）。
// 单条保存是 upsert、旧行还在，直接在库里按「本次没携带且为空才回填」取旧值；
// 与整图导入 ReplaceFishPaintLoc 的回填口径完全相同，避免两条写入路径规则漂移——
// 两处都读四个 Provided 标记（见 FishPaint.UnmarshalJSON），只补其一会让「A 服删空
// →导出→导入 B 服」被 B 服旧值顶回。回填后调用方会统一归一，库里历史上缺 x/z 的
// 旧点因此能被 NormalizeFixedPoints 回推成合法坐标，ValidateFixedPoints 不会误伤现网数据。
//
// 四个 Provided 标记表示本次请求显式携带了该列（含空数组/0）：空值是「清空」意图，
// 此时不再用库内旧值回填，否则空数组/0 永远被顶回旧值。SetFixedPoints 与整行保存
// 的 UnmarshalJSON 都会置位；老前端不带这些键时标记保持 false，仍走回填保护历史数据。
func (d *DB) reconcileInvisibleCols(ctx context.Context, p *FishPaint) {
	var fixed, bands, shared string
	var pref float64
	if err := d.SQL.QueryRowContext(ctx,
		`SELECT COALESCE(zone_fixed_points_json,'[]'), COALESCE(zone_depth_bands_json,'[]'),
		        COALESCE(zone_shared_points_json,'[]'), COALESCE(zone_pref_depth,0)
		   FROM fish_paint WHERE loc=? AND fish_key=?`, p.Loc, p.FishKey).Scan(
		&fixed, &bands, &shared, &pref); err != nil {
		return
	}
	if !p.FixedPointsProvided && len(p.FixedPoints) == 0 && fixed != "" && fixed != "[]" {
		_ = json.Unmarshal([]byte(fixed), &p.FixedPoints)
	}
	if !p.DepthBandsProvided && len(p.DepthBands) == 0 && bands != "" && bands != "[]" {
		_ = json.Unmarshal([]byte(bands), &p.DepthBands)
	}
	if !p.SharedPointsProvided && len(p.SharedPoints) == 0 && shared != "" && shared != "[]" {
		_ = json.Unmarshal([]byte(shared), &p.SharedPoints)
	}
	if !p.PrefDepthProvided && p.PrefDepth == 0 && pref != 0 {
		p.PrefDepth = pref
	}
}

// SaveFishPaint 整行 upsert。
func (d *DB) SaveFishPaint(ctx context.Context, p *FishPaint, who string) error {
	p.NormalizeCells()
	p.NormalizePoints()
	p.NormalizeZoneCells()
	p.NormalizeDepthBands()
	p.NormalizeFixedPoints()
	p.NormalizeSharedPoints()
	p.NormalizePrefDepth()
	// reconcileActivitySource 的互斥判定依赖归一后的输入，必须排在归一之后。
	// 它和 reconcileInvisibleCols 回填的库内旧值可能含历史脏点（缺 x/z），
	// 再归一一次补齐；各 Normalize 幂等，重复调用无副作用。
	d.reconcileActivitySource(ctx, p)
	d.reconcileInvisibleCols(ctx, p)
	p.NormalizeDepthBands()
	p.NormalizeFixedPoints()
	p.NormalizeSharedPoints()
	p.NormalizePrefDepth()
	if err := p.Validate(); err != nil {
		return err
	}
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO fish_paint(loc,fish_key,mode,weight,color,deep_min_m,cells_json,enabled,updated_ts,updated_by,group_name,zone_enabled,zone_mode,zone_points_json,zone_cells_json,zone_fixed_points_json,zone_depth_bands_json,zone_pref_depth,zone_shared_points_json)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(loc,fish_key) DO UPDATE SET
		   mode=excluded.mode, weight=excluded.weight, color=excluded.color,
		   deep_min_m=excluded.deep_min_m, cells_json=excluded.cells_json,
		   enabled=excluded.enabled, updated_ts=excluded.updated_ts, updated_by=excluded.updated_by,
		   group_name=excluded.group_name, zone_enabled=excluded.zone_enabled,
		   zone_mode=excluded.zone_mode, zone_points_json=excluded.zone_points_json,
		   -- PR-3 单独合入的窗口里，导入包可能不带 zone_cells（空串），此时保留库内旧格，
		   -- 不能把已有热点涂格清空；非空才覆盖。
		   zone_cells_json=CASE WHEN excluded.zone_cells_json = '' THEN fish_paint.zone_cells_json ELSE excluded.zone_cells_json END,
		   zone_fixed_points_json=excluded.zone_fixed_points_json,
		   zone_depth_bands_json=excluded.zone_depth_bands_json,
		   zone_pref_depth=excluded.zone_pref_depth,
		   zone_shared_points_json=excluded.zone_shared_points_json`,
		p.Loc, p.FishKey, p.Mode, p.Weight, p.Color, p.DeepMinM, p.CellsJSON(),
		boolInt(p.Enabled), float64(time.Now().UnixNano())/1e9, who, p.Group, boolInt(p.ZoneEnabled),
		normalizeFishZoneMode(p.ZoneMode), p.PointsJSON(), p.ZoneCellsJSON(),
		p.FixedPointsJSON(), p.DepthBandsJSON(), p.PrefDepth, p.SharedPointsJSON()); err != nil {
		return err
	}
	if err := d.refreshAutoFishActiveBoostTx(ctx, tx, p.Loc, p.FishKey, float64(p.Weight)); err != nil {
		return err
	}
	return tx.Commit()
}

// ReplaceFishPaintLoc 在一个事务里整图替换画笔配置，供 JSON 导入使用。
func (d *DB) ReplaceFishPaintLoc(ctx context.Context, loc string, rows []FishPaint, boosts map[string]FishBoost, who string) error {
	now := float64(time.Now().UnixNano()) / 1e9
	weights := make(map[string]float64, len(rows))
	for i := range rows {
		p := &rows[i]
		p.Loc = loc
		p.NormalizeCells()
		p.NormalizePoints()
		p.NormalizeZoneCells()
		p.NormalizeDepthBands()
		p.NormalizeFixedPoints()
		p.NormalizeSharedPoints()
		p.NormalizePrefDepth()
		// 与单条保存一致：读侧已固定涂格优先，导入两列并存时不再强制清空，
		// 避免老前端导出的整图 JSON 把库里已有深度带抹掉。
		if err := p.Validate(); err != nil {
			return err
		}
		weights[p.FishKey] = float64(p.Weight)
	}

	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// PR-1~PR-3 的老前端/老导出文件不认识这四列，导入行里恒为空。DELETE 之前先
	// 按 fish_key 留住旧值；插入时只在导入值为空时回填，新前端带来的非空值仍然生效。
	type extraCols struct {
		fixed, bands, shared string
		pref                 float64
	}
	old := map[string]extraCols{}
	oldRows, err := tx.QueryContext(ctx,
		`SELECT fish_key, COALESCE(zone_fixed_points_json,'[]'), COALESCE(zone_depth_bands_json,'[]'),
		        zone_pref_depth, COALESCE(zone_shared_points_json,'[]')
		   FROM fish_paint WHERE loc=?`, loc)
	if err != nil {
		return err
	}
	for oldRows.Next() {
		var key string
		var e extraCols
		if err := oldRows.Scan(&key, &e.fixed, &e.bands, &e.pref, &e.shared); err != nil {
			_ = oldRows.Close()
			return err
		}
		old[key] = e
	}
	if err := oldRows.Err(); err != nil {
		_ = oldRows.Close()
		return err
	}
	_ = oldRows.Close()

	if _, err := tx.ExecContext(ctx, `DELETE FROM fish_paint WHERE loc=?`, loc); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM fish_active_boost WHERE loc=?`, loc); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO fish_paint(loc,fish_key,mode,weight,color,deep_min_m,cells_json,enabled,updated_ts,updated_by,group_name,zone_enabled,zone_mode,zone_points_json,zone_cells_json,zone_fixed_points_json,zone_depth_bands_json,zone_pref_depth,zone_shared_points_json)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i := range rows {
		p := &rows[i]
		fixed, bands, shared := p.FixedPointsJSON(), p.DepthBandsJSON(), p.SharedPointsJSON()
		pref := p.PrefDepth
		if e, ok := old[p.FishKey]; ok {
			// 与 reconcileInvisibleCols 同一口径：只有「本次没携带该列」（老包/老前端
			// 不带键、Provided=false）才回填库内旧值。整图包经 JSON decode 时
			// FishPaint.UnmarshalJSON 按 key 出现与否置位，显式 []/0 是清空意图，
			// 不能被目标库旧值顶回。去掉四个字段的 omitempty 后新导出包恒带键。
			if !p.FixedPointsProvided && fixed == "[]" {
				fixed = e.fixed
			}
			if !p.DepthBandsProvided && bands == "[]" {
				bands = e.bands
			}
			if !p.PrefDepthProvided && pref == 0 {
				pref = e.pref
			}
			if !p.SharedPointsProvided && shared == "[]" {
				shared = e.shared
			}
		}
		if _, err := stmt.ExecContext(ctx,
			loc, p.FishKey, p.Mode, p.Weight, p.Color, p.DeepMinM, p.CellsJSON(),
			boolInt(p.Enabled), now, who, p.Group, boolInt(p.ZoneEnabled),
			normalizeFishZoneMode(p.ZoneMode), p.PointsJSON(), p.ZoneCellsJSON(),
			fixed, bands, pref, shared); err != nil {
			return err
		}
	}
	for fishKey, boost := range boosts {
		if boost.Boost <= 0 {
			return fmt.Errorf("%s 热点倍率必须大于 0", fishKey)
		}
		rarityClass := baitfirst.RarityClassForWeight(weights[fishKey])
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO fish_active_boost(loc,fish_key,boost,rarity_class,source,updated_ts)
			 VALUES(?,?,?,?,?,?)`,
			loc, fishKey, boost.Boost, rarityClass, boost.Source, now); err != nil {
			return err
		}
	}
	for i := range rows {
		p := &rows[i]
		if boost, ok := boosts[p.FishKey]; ok &&
			!strings.HasPrefix(boost.Source, autoFishActiveBoostPrefix) {
			continue
		}
		if err := d.refreshAutoFishActiveBoostTx(ctx, tx, loc, p.FishKey, weights[p.FishKey]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// TrimGlobalHotspotsToWater 水域更新后裁剪全域/深水鱼的热点格：落在水外的
// zone_cells 一律移除。区域鱼热点受活动区约束，由 ValidateHotspot 单独校验，
// 这里不碰。返回被裁剪的鱼数与格子数。水域为空表示全图皆水域，不做裁剪。
func (d *DB) TrimGlobalHotspotsToWater(ctx context.Context, loc string, water []WaterCell, who string) (int, int, error) {
	if len(water) == 0 {
		return 0, 0, nil // 未涂水域 → 全图皆水域，热点全部保留
	}
	paints, err := d.ListFishPaint(ctx, loc)
	if err != nil {
		return 0, 0, err
	}
	fishes, cells := 0, 0
	for i := range paints {
		p := &paints[i]
		if p.Mode == "area" || len(p.ZoneCells) == 0 {
			continue
		}
		valid := make(map[[2]int]bool, len(water))
		for _, c := range water {
			if c.Depth > 0 && (p.Mode != "deep" || float64(c.Depth) >= p.DeepMinM) {
				valid[[2]int{c.GX, c.GZ}] = true
			}
		}
		kept := make([][2]int, 0, len(p.ZoneCells))
		for _, zc := range p.ZoneCells {
			if valid[zc] {
				kept = append(kept, zc)
			} else {
				cells++
			}
		}
		if len(kept) == len(p.ZoneCells) {
			continue
		}
		p.ZoneCells = kept
		if err := d.SaveFishPaint(ctx, p, who); err != nil {
			return fishes, cells, err
		}
		fishes++
	}
	return fishes, cells, nil
}

// DeleteFishPaint 删除一条鱼的配置。
func (d *DB) DeleteFishPaint(ctx context.Context, loc, fishKey string) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM fish_paint WHERE loc=? AND fish_key=?`, loc, fishKey); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM fish_active_boost WHERE loc=? AND fish_key=?`, loc, fishKey); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearFishPaintLoc 清空整张地图的画笔配置（后台「清空此图」用）。
func (d *DB) ClearFishPaintLoc(ctx context.Context, loc string) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM fish_paint WHERE loc=?`, loc); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM fish_active_boost WHERE loc=?`, loc); err != nil {
		return err
	}
	return tx.Commit()
}

// FishPaintGroupFor 返回一条鱼当前所属分组；未配置或空组返回空串。
func (d *DB) FishPaintGroupFor(ctx context.Context, loc, fishKey string) string {
	var group string
	if err := d.SQL.QueryRowContext(ctx,
		`SELECT COALESCE(TRIM(group_name),'') FROM fish_paint WHERE loc=? AND fish_key=?`, loc, fishKey).Scan(&group); err != nil {
		return ""
	}
	return strings.TrimSpace(group)
}

// FishPaintGroupKeys 返回同组其它鱼的 key（不含 exclude），用于把活跃区设置同步整组。
func (d *DB) FishPaintGroupKeys(ctx context.Context, loc, group, exclude string) ([]string, error) {
	group = strings.TrimSpace(group)
	if group == "" {
		return nil, nil
	}
	rows, err := d.SQL.QueryContext(ctx,
		`SELECT fish_key FROM fish_paint WHERE loc=? AND TRIM(group_name)=? AND fish_key<>? ORDER BY fish_key`, loc, group, exclude)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []string{}
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil && k != "" {
			keys = append(keys, k)
		}
	}
	return keys, rows.Err()
}

// SetFishPaintZoneConfigForKeys 把活跃区模式与固定点位整组同步；只改这两列，不碰涂色/权重。
func (d *DB) SetFishPaintZoneConfigForKeys(ctx context.Context, loc string, keys []string, mode string, points [][2]int) error {
	if len(keys) == 0 {
		return nil
	}
	mode = normalizeFishZoneMode(mode)
	seen := map[[2]int]struct{}{}
	deduped := make([][2]int, 0, len(points))
	for _, pt := range points {
		k := [2]int{pt[0], pt[1]}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		deduped = append(deduped, k)
	}
	p := FishPaint{ZoneMode: mode, Points: deduped}
	raw := p.PointsJSON()
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, key := range keys {
		res, err := tx.ExecContext(ctx,
			`UPDATE fish_paint SET zone_mode=?,zone_points_json=? WHERE loc=? AND fish_key=?`,
			mode, raw, loc, key)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("活跃区配置目标 %s 不存在或已被删除", key)
		}
	}
	return tx.Commit()
}

// SetFishPaintZoneConfigs 在一个事务中批量保存每条鱼各自的活跃区模式和固定点位。
func (d *DB) SetFishPaintZoneConfigs(ctx context.Context, loc string, items []FishZoneConfigItem) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, item := range items {
		mode := normalizeFishZoneMode(item.ZoneMode)
		seen := make(map[[2]int]struct{}, len(item.ZonePoints))
		points := make([][2]int, 0, len(item.ZonePoints))
		for _, pt := range item.ZonePoints {
			if _, ok := seen[pt]; ok {
				continue
			}
			seen[pt] = struct{}{}
			points = append(points, pt)
		}
		p := FishPaint{Points: points}
		res, err := tx.ExecContext(ctx,
			`UPDATE fish_paint SET zone_mode=?,zone_points_json=? WHERE loc=? AND fish_key=?`,
			mode, p.PointsJSON(), loc, item.FishKey)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("活跃区配置目标 %s 不存在或已被删除", item.FishKey)
		}
	}
	return tx.Commit()
}

// SetFishPaintZoneEnabled 只切换一条鱼的活跃区总开关，不碰其它画笔字段。
func (d *DB) SetFishPaintZoneEnabled(ctx context.Context, loc, fishKey string, enabled bool) error {
	_, err := d.SQL.ExecContext(ctx,
		`UPDATE fish_paint SET zone_enabled=? WHERE loc=? AND fish_key=?`,
		boolInt(enabled), loc, fishKey)
	return err
}

// existingPointQuota 读取本鱼库里已有的热点几何计数，供所有写入口保留历史重复点。
// 新上送的重复点仍由 Dedup* 收敛；只有库里本来就有多个的才留多个。
// shared 选择同科临时热点列；列名只取下面两个固定字面量，不拼接外部输入。
func (d *DB) existingPointQuota(ctx context.Context, loc, fishKey string, shared bool) map[string]int {
	column := "zone_fixed_points_json"
	if shared {
		column = "zone_shared_points_json"
	}
	var raw string
	if err := d.SQL.QueryRowContext(ctx,
		`SELECT `+column+` FROM fish_paint WHERE loc=? AND fish_key=?`, loc, fishKey,
	).Scan(&raw); err != nil || raw == "" {
		return nil
	}
	var pts []paint.FixedPoint
	if err := json.Unmarshal([]byte(raw), &pts); err != nil || len(pts) == 0 {
		return nil
	}
	p := paint.FishPaint{}
	if shared {
		p.SharedPoints = pts
		p.NormalizeSharedPoints()
		pts = p.SharedPoints
	} else {
		p.FixedPoints = pts
		p.NormalizeFixedPoints()
		pts = p.FixedPoints
	}
	quota := make(map[string]int, len(pts))
	for _, fp := range pts {
		quota[paint.FixedPointGeomKey(fp)]++
	}
	return quota
}

// existingFixedPointQuota 是自身热点的快捷入口（SaveFishPaint / ReplaceFishPaintLoc / SetFishPaintFixedPoints 共用）。
func (d *DB) existingFixedPointQuota(ctx context.Context, loc, fishKey string) map[string]int {
	return d.existingPointQuota(ctx, loc, fishKey, false)
}

// SetFishPaintFixedPoints 只覆盖本鱼的热点几何 JSON，不动水带/pref/权重/模式/开关。
// 去重统一在这里做：service 的 SetFixedPoints 拿不到库，这里按库里既有名额保留重复点，
// 否则编辑器「只存热点几何」会删掉历史重复点。
func (d *DB) SetFishPaintFixedPoints(ctx context.Context, loc, fishKey string, points []paint.FixedPoint, who string) error {
	p := paint.FishPaint{FixedPoints: points}
	p.NormalizeFixedPoints()
	p.DedupFixedPoints(d.existingFixedPointQuota(ctx, loc, fishKey))
	_, err := d.SQL.ExecContext(ctx,
		`UPDATE fish_paint SET zone_fixed_points_json=?, updated_ts=?, updated_by=? WHERE loc=? AND fish_key=?`,
		p.FixedPointsJSON(), float64(time.Now().UnixNano())/1e9, who, loc, fishKey)
	return err
}

// SetFishPaintGroup 只改本鱼的科组归属，不碰权重/水带/自身热点。
func (d *DB) SetFishPaintGroup(ctx context.Context, loc, fishKey, group string, who string) error {
	_, err := d.SQL.ExecContext(ctx,
		`UPDATE fish_paint SET group_name=?, updated_ts=?, updated_by=? WHERE loc=? AND fish_key=?`,
		strings.TrimSpace(group), float64(time.Now().UnixNano())/1e9, who, loc, fishKey)
	return err
}

// SetFishPaintSharedPoints 只覆盖一条鱼的同科临时热点 JSON。
// 与自身热点同口径：系统重算同科点时也要保住库里已有的重复名额。
func (d *DB) SetFishPaintSharedPoints(ctx context.Context, loc, fishKey string, points []paint.FixedPoint, who string) error {
	p := paint.FishPaint{SharedPoints: points}
	p.NormalizeSharedPoints()
	p.DedupSharedPoints(d.existingPointQuota(ctx, loc, fishKey, true))
	_, err := d.SQL.ExecContext(ctx,
		`UPDATE fish_paint SET zone_shared_points_json=?, updated_ts=?, updated_by=? WHERE loc=? AND fish_key=?`,
		p.SharedPointsJSON(), float64(time.Now().UnixNano())/1e9, who, loc, fishKey)
	return err
}
