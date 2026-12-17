# 导入地理生态优化鱼权重并接通双端同步

Status: done

## Problem Statement

服务器原有鱼种权重来自 rf4info 周档统计，和当前地理生态实测分布不一致；生态编辑器新建配置时使用的是早期人工生成的 `brush_weight_preset`，既不读服务器鱼种权重表，也不随鱼种页人工覆盖变化。于是同一个水域的「鱼种页人工覆盖权重」「生态编辑器基础权重」「热点倍率取权重」三处口径分叉，改一边不会同步另一边，后台展示与判鱼链使用的真源不一致。

用户提供的 `fish_config_all_地理生态优化_全覆盖启用.csv` 给出 18 个水域 602 对鱼种的优化后相对权重。该表按图内相对值给出，各图最大值约 38–60，判鱼时按同一分母等比参与；不需要把库内最大值硬写成 100，但生态编辑器整数上限必须与服务器静态原值 100 一致（已由前置 PR 的 `PaintWeightCap=100` 收敛）。

## Solution

1. 新增迁移 `00131_geo_fish_weight_override.sql`：把 CSV 的 602 行写入 `fish_weight_override` 作为人工覆盖，写入者标为 `fish_config_all_geo_20261217`，不冒充 `rf4info` 官方周档；CSV 未列出的北顿涅茨河 `bs_salmon` 保留原有覆盖行，避免名册出现「有鱼无权重」。
2. 迁移同步把已有 `fish_paint.weight` 与 `brush_weight_preset.weight` 收敛到覆盖表的同一整数值，按 `[1,100]` 夹取；并重算 `source` 以 `fish_config_all` 开头的自动热点倍率，手改倍率不动。静态渔获数 `loc_fish.catches` 与统计基线 `fish_weight_base` 均不改动，只保留缺行兜底语义。
3. `FishPaintPresets` / `FishPaintPresetWeight` 真源改为 `fish_weight_override` → `fish_weight_base` → `loc_fish.catches`，不再读早期预设表。
4. 写入双向同步：`SaveFishPaint` / `ReplaceFishPaintLoc` 把生态基础权重写回 `fish_weight_override`；`SaveAdminFishConfig` 把鱼种页人工覆盖写回已存在的 `fish_paint`（夹到 100）；`ResetAdminFishConfig` 恢复默认后也把生态权重同步回落到同一有效权重。
5. 热点倍率取权重时按 `fish_paint` → `fish_weight_override` → `brush_weight_preset` 的顺序回退；无显式倍率行时仍要求存在 `fish_paint` 才回退自动倍率，避免删除生态配置后靠人工覆盖把旧倍率“复活”。

## Verification

- `TestFishPaintPresetsUseServerWeightTable`：预设权重取覆盖表 42，而不是旧预设表 99。
- `TestFishWeightOverrideAndPaintSyncBothWays`：鱼种页与生态编辑器互相同步；覆盖权重 150 保留原值、生态权重夹到 100；`loc_fish.catches` 前后不变。
- `TestResetAdminFishConfigSyncsPaintFallback`：恢复默认后生态权重回落到基线/静态兜底。
- `TestReplaceFishPaintLocSyncsServerWeightTable`：整图导入每行都写回覆盖表。
- `TestFishActiveBoostUsesOverrideWhenPaintMissing`：无 paint 行但有自动倍率行时仍按覆盖表重算档位。
- `TestGeoWeightMigrationSyncsNonCsvFish`：CSV 未列出的鱼迁移后覆盖表与生态权重仍一致。
- `TestDeleteFishPaintRemovesBoost`：删除生态配置后不会残留/复活热点倍率。
- VS 运行库导入后核验：覆盖表 603 行（CSV 602 + 兜底 1），名册缺权重 0，覆盖表与 `fish_paint`、`brush_weight_preset` 不匹配 0，`loc_fish.catches` 与导入前备份 430 行逐行一致。
- `go build ./...`、`go vet ./...`、`go run ./tools/doccheck`、`go test ./...` 全通过。
