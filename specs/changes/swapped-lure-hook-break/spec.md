# 修复拟饵上换装钩断件被拒绝

Status: done

## Problem Statement

换装到拟饵子钩位上的钩是独立 `item` 行（category 12），但它的 `rig_guid`
指向宿主拟饵而不是竿。服务端 `17/9` 断件上报的挂载归属校验
`breakReportMounted` 只认三种直挂关系：

- `part.RigGUID == rod.GUID`；
- 竿实例 f5 快照里的 `cat12` 组件；
- `rig_component` 表里该竿的 `slot12` 行。

换装钩三条都不命中（`rig_guid` 是拟饵、竿 f5 只列了拟饵 `cat17`、
`rig_component` 无 `slot12`），于是被误判 `断件不在该钓组中` 而拒收。
客户端每次满红都正确判定断钩并发 `17/9`，服务端却持续丢弃，玩家看到
力度条满几分钟、钩始终不断，而其它件（拟饵、线、轮）照常断裂。

实机证据：运行库日志在数分钟内连续出现 `17/9 断件处理失败 rod=866274d1
err=断件不在该钓组中`（同一 call 序列上百次）；换装钩 `triple_20009_2`
（`Express Fishing Stinger Triple S2`，强度 6.44kg）实例 `rig_guid` 指向
拟饵 `spinnerbaits_2277`；断件开关确认关闭、客户端 Frida 抓包确认判定与
上报均正常。现象对任意换装钩成立，与钩的具体定义无关。

注意断件链上有**两道**独立归属校验，都在 `gear_damage.go`：
`validateBreakReport`（上报入口）与 `breakComponentTx`（断件执行），
两道都必须放行，否则出现"校验通过但执行失败"。

## Solution

- 新增 `swappedLureHookMounted`：沿 `mountedLureGUID` 取竿上已挂拟饵，
  用 `ItemToTree` + `deepGUIDs` 检查换装钩 GUID 是否在该拟饵的子钩树里。
  这是换装钩唯一合法的挂载路径。
- `validateBreakReport`：`breakReportMounted` 失败且断件品类为钩时，
  改用 `swappedLureHookMounted` 复核，命中则放行。
- `breakComponentTx`：同样在直挂校验失败时用该方法兜底。判定必须在
  `BeginTx` 之前完成并把结果缓存成布尔值——深扫走 `s.DB` 的独立连接，
  放进事务会在单连接 SQLite 上死锁；且其读取的是断件前已提交的挂载关系，
  置于事务外语义也正确。
- 兜底**只扫已挂拟饵这一条路径**，不扫整棵竿树或全部 `rig_component`：
  错挂到其它槽位（如浮漂槽）的钩不得借兜底通过归属校验。
- 校验通过后沿用既有断件裁决：钩作为独立终端件销毁，不伤拟饵、竿、线、轮。

### 幽灵钩残留（断件路径激活后的续修）

打通换装钩断件后暴露第二处缺口：原 `breakComponentTx` 沿用直挂钩清理，
只删 item 行并重建竿 f5，没清宿主拟饵侧的 f0 钩数组和 `lure_hook_positions`
KV。当次下发竿树不含钩、表现正常，但任何重新 `ItemToTree(lure)` 的场景
（重登 / 切场景 / 4/5 / 14/2）都会把已删钩重新投影出来，
`lureActiveHookGUID` 也指向它，补饵/换钩可能被引向不存在的钩。
实机表现：炸钩后拟饵仍在，需再炸一次才消失。

- 新增 `detachBrokenLureHookTx`（`lure_hooks.go`）：断钩事务内、删除钩 item 行
  **之前**，从宿主拟饵 f0 钩数组摘掉该钩对象，同步清钩位 KV、
  重算活动钩下标、更新 `bait_hook` 关联与 `rig_component` 幽灵行。
  复用 `lureHookRemoveCommit` 的清理序列但**不退包**（钩已随断件销毁）。
  直挂竿的钩 `rig_guid` 不是拟饵，不会被识别为换装钩。
- 未采用"投影时按 item 行存在性过滤"的单项方案：那只遮住显示，
  KV 与 `lureActiveHookGUID` 仍指向已删钩，补饵/换钩依旧可能拒。

### 归属判定边界修复（P1-1 / P2-1 / P2-2 / P2-3）

第一版用 `mountedLureGUID`（rig_component 投影优先、只取首个 cat17）+ 事务前
缓存 `hookInRodTree` 覆盖事务内校验，暴露四个缺陷，一并重写：

- **P1-1 跨竿误删**：过期投影把宿主拟饵的 `rig_component.rig_guid` 改指 B 竿，
  B 竿竟能通过校验并删掉 A 竿的钩。改为：归属判定按**钩自身 rig_guid** 定位
  宿主，并要求宿主 item 行 `RigGUID == rod.GUID`、出现在 rod f5 的 cat17 里；
  执行阶段在**同一写事务内**用 `GetItemByGUIDTx` 重读 rod/钩/宿主重新裁决，
  不再用事务前缓存覆盖（新建纯函数 `swappedLureHookHost`）。
- **P2-2 非首个拟饵**：`mountedLureGUID` 只取首个 cat17，双拟饵钓组第二枚上的
  换装钩被误拒。改为遍历竿 f5 **全部** cat17 组件核对宿主。
- **P2-1 误摘其它拟饵**：断换装子钩时钩不在竿 f5 的 cat12，`hooks` 为空使
  `singleHook` 误为真，把每枚"映射到不存在钩"的完好拟饵当钩上饵摘回背包。
  改为断换装钩时禁用单钩推断（`singleHook := hostLureGUID=="" && len(hooks)<=1`），
  只认精确映射到断钩的饵；活动钩映射由 `detachBrokenLureHookTx` 按新活动钩重算。
- **P2-3 无关拟饵异常阻断直挂钩**：执行阶段曾对**所有**钩先构建拟饵树，某枚
  无关拟饵 `lure_hook_positions` 容量不符就抛错，直挂钩断件被阻断。改为**先判
  直挂**，只有直挂未命中且钩 rig_guid 指向拟饵时才复核子钩归属。

### 回包树同步（钩断后仍可拉鱼 / 拉上来鱼消失）

断件归属打通后实机再暴露一处：换装钩断裂后客户端仍能继续搏鱼，收上来鱼却
消失；进钓组页显示"正常"，换饵后才看到钩断。根因是**回包没带宿主拟饵的
新树**：换装钩不在竿 f5 的 cat12 里，断钩后竿树内容不变，而
`buildFightItemsForGear(full=true)` 只推竿树+线树、不含拟饵树，
`UpdatedTrees` 也只有竿 GUID。客户端本地钩组实例仍带着已断钩，搏鱼状态机
不结束；服务端会话已被 `applyGearBreakState` 清空，客户端迟来的结算找不到
`Pending` → 鱼消失。直挂钩无此问题，因为它断时竿 f5 的 cat12 组件消失、
竿树变化被推送。

- `gearBreakOutcome` 新增 `HostLureGUID`，`breakComponentTx` 断换装钩时记录宿主。
- `breakComponentTx` 把宿主拟饵 GUID 加入 `updated`，使其清理后的树
  （f0 钩数组已空）随 11028 更新段下发；`pushGearBreakVisuals` 也把它加入
  4/22 同步列表，搏鱼中的钩组实例即时刷新。
- 纯服务端状态与库表清理不变；仅补齐推送给客户端的新树。

### 停搏鱼信号（f0，IDA 实证）

补了回包树后显示正确，但搏鱼仍停不下来。IDA 逆向客户端 `11028` 回调
`icmffdlemgc.inigefidmam`（`0x1805E67C0`）实证：

```c
if ( *(_BYTE *)(a2 + 0x38) != 0 )   // a2 = 11028 响应对象 afaglefjfpn
    lklhemjaeij(fishingSet);        // 0x1805E68F2：渔具复位 state0 / 摘鱼 = 停搏鱼
else
    fishingSet 状态置 0D96B0/890544（失败态，不停）
```

`a2+0x38` 对应 `11028` 的 **f0 断线标志**（`buildGearBreakResult` 字段 0）。
钩断时 f0=0 → 客户端不调 `lklhemjaeij`；而钩组实例按拟饵容器在中鱼时
ctor 锁定，推树只刷新显示、动不到实例 → 搏鱼停不下来。历史上"断一颗钩
直接停"是 P2-1 误摘宿主拟饵时移除清单删了拟饵模型、连带钩组销毁的副作用，
修掉误摘后这条路径也没了。断竿能停同理（移除清单含竿本体）；断线靠 f0=1。

- `gearBreakOutcome` 新增 `StopFight`，**只控制回包 f0**，不进 `LineBroken`
  （服务端计数/跑鱼文案/线长口径完全不变），避免把钩断记成断线。
- 断钩**一律**置 `StopFight=true`（f0=1 → 客户端停搏鱼），不区分单钩/多钩：
  断钩即 f0=1 + 服务端清鱼，保持"客户端停、服务端清"一致，避免客户端已停
  而服务端留 Pending 的脏状态。
- 装备层其余钩位不受影响（`TestMarineArmBreakOneHookKeepsOthers` 断言断一颗
  后其余 3 个钩位仍完好）。
- 客户端停搏鱼文案仍由 category 决定（钩 cat12 → `kItemState_HookBroken`），
  与 f0 解耦，故置 f0=1 不会把钩断播成断线。

### 关于多钩方案的取舍（已回退）

曾尝试多钩断一颗时保留鱼（`MultiHookKeepFight`，f0=0、不清鱼），实机搏鱼
仍不自动结束（用户："依旧还在博鱼"）。最终回退该方案：删除字段、
`rigHasHooksRemaining`、相关 handler 分支与单测，统一走 f0=1 + 清鱼。

## Testing Decisions

- 新增 `swapped_lure_hook_break_test.go`：用 `spin_10001_S60MH` +
  `spinnerbaits_1244` + `triple_20569` 复刻"拟饵挂竿、独立钩换装到子钩位"。
  先断言直挂校验确实落空（确保覆盖目标 bug），再断言校验通过、
  断件执行销毁钩且拟饵与竿不受损。
- 幽灵钩回归断言：断钩后重新 `ItemToTree(lure)` 的 GUID 集合不含已删钩、
  `lureActiveHookGUID` 不再指向它、`lure_hook_positions` KV 不残留其 GUID。
  该断言在关闭 `detachBrokenLureHookTx` 调用时确实失败，确认能捕获 bug。
- 宿主动作断言：断钩后宿主拟饵 `container=="rig"`、`rig_guid==rod.GUID`、
  竿 f5 仍含 cat17 拟饵、`RemovedGUIDs` 只含断钩。
- 回包树同步断言：`outcome.HostLureGUID==宿主拟饵`、且 `UpdatedTrees` 含该
  拟饵的新树、树中不含已断钩 GUID。该断言在移除宿主拟饵注入时确实失败
  （roots 只剩竿 GUID），确认能捕获"钩断后仍可拉鱼"的 bug。
- 停搏鱼断言：单钩与多钩断后 `outcome.StopFight==true` 且 `buildGearBreakResult`
  的 f0 非0。`TestMarineArmBreakOneHookKeepsOthers` 断言多钩断一颗也 `StopFight==true`
  （其余钩位仍完好）。禁用 StopFight 设置时单钩用例确实失败，确认能捕获
  "钩断搏鱼停不下来"的 bug。
- 多拟饵断言：`TestSwappedHookOnSecondLureIsAccepted` 对双拟饵钓组里任意一枚
  拟饵上的换装钩（含非首个 326 槽）断件都断言 `StopFight==true` 且 11028 f0 非0，
  确保多拟饵场景断钩也停搏鱼。
- 更新 `TestHookBreakDetachesComponentKeepsRod`：钩断时 f0 期望由 0 改为 1
  （停搏鱼信号），原先的 f0=0 正是停不下来的错误行为。
- 新增 `swapped_lure_hook_edge_test.go` 覆盖四个边界：P2-2 双拟饵第二枚钩断件
  通过；P2-1 断非活动换装钩后两枚拟饵仍挂竿、活动钩与 `bait_hook` 映射完好、
  `RemovedGUIDs` 不含拟饵；P1-1 过期投影跨竿断件被拒、A 竿钩不被删；P2-3 无关
  拟饵钩位容量异常不阻断直挂钩断件。四个测试在回退到修复前代码时全部精确失败。
- 保留 `embedded-hook-break`（拟饵出厂内嵌钩）用例通过，区分内嵌钩与换装钩。
- 保留 `TestInvalidBreakReportPreservesCatchAndEquipment` 的全部边界用例，
  特别是 `wrong projection slot`：错挂到浮漂槽的钩必须仍被拒绝。
- 定向测试（用户要求不跑全量）：相关断件/拟饵钩用例 `-parallel 1` 通过；
  `go vet`、`go build ./...` 通过。此前全量 `-parallel 1` 曾通过（462s）。

## Out of Scope

- 不改变客户端断件触发条件、钩强度公式或断件概率。
- 不改变钩的 category、rig_guid 语义或装配流程。
- 不调整钓具助手"满红不爆"开关（本次故障与该开关无关）。
- 不改变拟饵出厂钩的既有断件路径。
