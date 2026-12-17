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
  **之前**，从宿主拟饵（`comp.RigGUID`）f0 钩数组摘掉该钩对象，同步清钩位 KV、
  重算活动钩下标、更新 `bait_hook` 关联与 `rig_component` 幽灵行。
  复用 `lureHookRemoveCommit` 的清理序列但**不退包**（钩已随断件销毁）。
  直挂竿的钩 `rig_guid` 不是拟饵，被 `isLureRow` 挡成幂等空操作。
- 未采用"投影时按 item 行存在性过滤"的单项方案：那只遮住显示，
  KV 与 `lureActiveHookGUID` 仍指向已删钩，补饵/换钩依旧可能拒。

## Testing Decisions

- 新增 `swapped_lure_hook_break_test.go`：用 `spin_10001_S60MH` +
  `spinnerbaits_1244` + `triple_20569` 复刻"拟饵挂竿、独立钩换装到子钩位"。
  先断言直挂校验确实落空（确保覆盖目标 bug），再断言校验通过、
  断件执行销毁钩且拟饵与竿不受损。
- 幽灵钩回归断言：断钩后重新 `ItemToTree(lure)` 的 GUID 集合不含已删钩、
  `lureActiveHookGUID` 不再指向它、`lure_hook_positions` KV 不残留其 GUID。
  该断言在关闭 `detachBrokenLureHookTx` 调用时确实失败，确认能捕获 bug。
- 保留 `embedded-hook-break`（拟饵出厂内嵌钩）用例通过，区分内嵌钩与换装钩。
- 保留 `TestInvalidBreakReportPreservesCatchAndEquipment` 的全部边界用例，
  特别是 `wrong projection slot`：错挂到浮漂槽的钩必须仍被拒绝。
- 全量 `go test` 默认并行度下偶发 `context deadline exceeded`（并发抢内存库
  槽位，非逻辑失败）；`-parallel 1` 全量通过（462s）。`go vet`、`go build ./...` 通过。

## Out of Scope

- 不改变客户端断件触发条件、钩强度公式或断件概率。
- 不改变钩的 category、rig_guid 语义或装配流程。
- 不调整钓具助手"满红不爆"开关（本次故障与该开关无关）。
- 不改变拟饵出厂钩的既有断件路径。
