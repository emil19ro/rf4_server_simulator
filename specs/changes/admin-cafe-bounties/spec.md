# 后台管理咖啡厅悬赏（鱼种 / 条数 / 重量 / 银币 / 周期）

Status: done

## Problem Statement

咖啡厅的 10 条悬赏完全由编译期数据 `internal/gameserver/assets/cafe_reward_templates.json` 决定：改鱼种、条数、最低重量、悬赏银币或刷新周期都必须改文件、重新编译并发布，管理端没有任何入口。运维想临时调整某个水域的悬赏（活动、补偿、测试）只能发新版本，且全局 `cafe_order_time_scale` 只能等比缩放，改不了单条的周期。

## Solution

管理后台新增「咖啡厅悬赏」页：选水域后编辑 10 个槽位的鱼种、条数、最低重量、悬赏银币和独立刷新周期，保存即写入本服数据库；未配置的水域继续使用内置报价，「恢复内置」删除该水域的覆盖。页面另提供「立即刷单」：强制重建该水域 10 个订单并从点击时刻重新计时，不必等当前时间窗结束。保存或刷单后，客户端重新进入该水域（或重新登录）即可按新配置生成，不需要重启或重新发布；交单校验、扣鱼、发银币与回执幂等仍走原有事务。

## User Stories

1. 作为服主，我希望在后台按水域改悬赏的鱼种、条数、最低重量、银币和周期，以便临时做活动或修正不合理的订单，而不用重新编译服务端。
2. 作为服主，我希望恢复内置报价时只影响选中的水域，其他水域与玩家已接的订单保持不变。
3. 边界：保存后已经刷新出来的旧订单不改变，到期后按新配置轮换；同一水域所有玩家仍看到同一套订单，完成状态仍按玩家记录。
4. 边界：后台把槽位配成该水域名册里没有的鱼或非法数值时，保存被拒绝并指出具体槽位，不写入半套配置。

## Implementation Decisions

- 存储：新增迁移 `internal/store/migrations/00103_cafe_bounty.sql`，建 `cafe_bounty_water(level_key, version, updated_by, updated_ts)` 与 `cafe_bounty_slot(level_key, slot, species, min_weight_g, quantity, reward_cents, period_seconds)`；`00104_cafe_bounty_refresh.sql` 建 `cafe_bounty_refresh(level_key, refreshed_at, refreshed_by, refreshed_ts)`。保存整水域 10 槽在单事务内替换并递增 `version`，重置删除对应行。只写玩家库，不碰静态库。
- 立即刷单：`RefreshCafeBountyWater` 写入 `refreshed_at` 锚点（已有覆盖时同时强制递增版本，没有覆盖时只写锚点），锚点严格递增（同一秒连点两次也换一批）；生成侧把相位钉到锚点（`phase = refreshed_at % period`，与确定性相位撞车时回退 1 秒），使当前这一轮从点击时刻重新计时。内置报价水域同样可刷单，不需要先保存覆盖——否则「恢复内置」后页面会陷入「先保存才能刷单 / 内置无需保存」的死循环。
- 生成：`internal/gameserver/cafe_pricing.go` 优先读 `cafe_bounty_slot`，按槽位生成订单；周期取槽位的 `period_seconds`，无锚点时相位由 `(level, slot)` 确定性推导，有锚点时用刷单时刻。奖励取槽位的固定分值。`PricingVersion` 用 `1_000_000 + version`，避免与内置版本（当前 2）在 `cafe_order` 的唯一键上撞车；版本递增后新配置会立即生成新的订单行。
- 回退：该水域没有槽位行时走原 `calibratedCafeTemplates`（内置 JSON + 名册），无锚点时行为与改动前完全一致；全局 `cafe_order_time_scale` 只作用于内置路径，不缩放后台配置的周期。
- 管理端：`internal/admin/cafe_bounties.go` 提供 `GET /api/cafe/bounties`（匿名只读：水域列表、该水域名册、当前槽位、覆盖状态与刷单锚点）、`POST /api/cafe/bounties`（登录，保存 10 槽并审计 `cafe_bounty_save`）、`POST /api/cafe/bounties/refresh`（登录，立即刷单并审计 `cafe_bounty_refresh`）、`POST /api/cafe/bounties/reset`（登录，删除覆盖并审计 `cafe_bounty_reset`）。未覆盖水域返回内置报价的当前一轮作为编辑起点。
- 校验：必须 10 个槽位且序号 0–9 不重复；鱼种必须在该水域名册内；最低重量 1–2000000 克；条数 1–1000；悬赏 1–1000000000 分；周期 60–604800 秒（1 分钟–7 天）。不按 `species_weight.max_g` 卡重量：内置 1716 条报价里有 354 条最低重量超过该值，且 `max_g` 只是参考重量（约战/长度换算用），不是发鱼硬上限；按它卡会让后台无法复现内置同规格订单。
- 数据一致性：`GetCafeBountyWater` 用一条 `LEFT JOIN` 同时读版本与槽位，避免跨进程保存夹在两次查询之间时拿到「旧版本 + 新槽位」。
- 前端：`internal/admin/web/app/pages/cafe.js` 加导航「咖啡厅悬赏」，槽位表格内联编辑，切换水域/离开页面前提示未保存；文案进 `locales/{zh,en,ru,ja,fr}.json`，`locales.data.js` 由 `tools/gen_admin_i18n.py` 生成。
- 协议不变：仍只改 20/3 下发的订单内容与截止时间；20/4 交单请求与响应形状、`cafe_order`/`cafe_order_completion` 表结构、幂等键都不变。
- 回滚：删除后台覆盖即可回到内置报价；迁移只新增表，旧库可直接升级。回退到旧二进制不会因新表在 `Migrate` 失败，launcher 通常仍能启动；但旧二进制若之后触发重新 seed（静态数据集变化）或手动跑 `cmd/seed`，`ValidateTableOwnership` 会因新表未登记而失败。届时先删除 `cafe_bounty_water` / `cafe_bounty_slot` / `cafe_bounty_refresh` 或恢复备份。

## Testing Decisions

- 存储层（真实 SQLite，`internal/store/repos_cafe_bounty_test.go`）：保存 10 槽 → 读回一致且版本为 1；相同内容再次保存版本不变，内容变化才递增并替换槽位；立即刷单递增版本并写入锚点，内置水域刷单只写锚点且 `GetCafeBountyAnchor` 读得到；重置后读空、版本与锚点归零；槽位数/序号/重量/条数/悬赏/周期/鱼种长度越界时拒绝且不落库。
- 生成层（`internal/gameserver/cafe_bounty_override_test.go`，静态库导入现有 helper）：配置某水域后 `cafeTemplates` 返回 10 条，逐条断言鱼种、最低重量、条数、奖励、周期与配置一致，`PricingVersion=1_000_000+version`；同一时刻结果稳定；`cafe_order_time_scale` 不改变覆盖路径的周期；立即刷单后相位等于锚点取模、订单到期时间等于锚点加周期；重置后回到内置模板（版本为内置 `pricingVersion`）；内置水域刷单后相位锚定、订单行全部换新，重置锚点后回到确定性相位。期望值是测试里写入的字面量，不是再调一次保存逻辑。
- 管理端（`internal/admin/cafe_bounties_test.go`）：登录后保存合法 10 槽返回 200，GET 反映覆盖与版本；9 槽、名册外鱼种、周期/重量/悬赏/条数越界、重复槽位分别 400；超过静态 `max_g` 的合法重量可保存；立即刷单返回递增版本与锚点且 GET 一致，内置水域刷单返回版本 0 与锚点、未知水域刷单 400；重置未知水域 400，重置已覆盖水域恢复未覆盖；未登录 POST 401；审计表出现 `cafe_bounty_save`/`cafe_bounty_refresh`/`cafe_bounty_reset`。
- 回滚后变红：删掉迁移表或把 `cafeTemplates` 的覆盖分支去掉，生成层与管理端测试都会红。

## Out of Scope

- 不做按玩家/按次随机池；每个槽位就是一条确定配置（同水域同时间窗共享）。
- 不改内置 JSON 的报价算法、稀有变种抽取与 `cafe_order_time_scale` 语义；后台配置不参与稀有单随机。
- 不做订单级别的“立即作废已发出订单”；版本递增只影响下一批生成。
- 不做订单列表推送：没有可复用的 20/3 推送约定，立即刷单后需客户端离开并重新进入该水域（或重新登录）才会重新拉取。
- 不改 20/3、20/4 协议字段与客户端 UI。

## Further Notes

- `[事实]` 现有生成入口是 `internal/gameserver/cafe_pricing.go` 的 `calibratedCafeTemplates`，订单键为 `(scene, batch_start, period_seconds, ordinal, pricing_version)`，见 `internal/store/repos_cafe.go`。
- `[事实]` 订单板按水域共享、完成状态按玩家记录（`cafe_order_completion`），后台配置沿用这一语义。
- `[事实]` 内置报价资产是 `//go:embed`，修改必须重新编译；本改动不改变该资产格式。
- `[事实]` 内置 1716 条报价中 354 条的 `minWeightG` 大于 `species_weight.max_g`（如 bream 5550g vs 1500g）；`max_g` 只用于约战/长度换算，不是发鱼硬上限，因此后台不按它拒收重量。
