# 默认后台的浏览器回归进入 CI

Status: done

## Problem Statement

默认 PR 检查不执行已有浏览器用例。登录、玩家操作和设置保存即使在页面中失效，Go 检查也可能通过。

## Solution

在 CI 运行三个使用默认页面的测试文件。失败或未成功运行时，保留原有 Go 门禁并让 Test 汇总检查失败。

## User Stories

1. 维护者能在合并前发现后台登录、玩家删除和设置保存的页面回归。
2. 单个浏览器作业失败时，仍能看到 Go 检查结果。

## Implementation Decisions

在 .github/workflows/ci.yml 增加独立 Linux 作业，使用 Node 24、固定版本 Playwright 和 Chromium，测试文件串行运行。当前登录 4 项、玩家管理 3 项、设置与钩号 4 项，至少 11 项通过且无跳过或待办才放行。保留全部既有触发条件、Go 套件及构建检查。三个文件均使用 index.html，不计入只访问 legacy.html 的用例。无数据、协议或客户端兼容变更。回退本次 CI 提交可撤销。

## Testing Decisions

核对工作流中测试入口与 Test 的依赖。实际执行三份浏览器用例，覆盖登录、删除确认与失败保留、设置保存重试和鲤鱼钩筛选。核对 Go 或 UI 任一失败和跳过时汇总失败。回退后工作流接线检查应失败。远端运行与维护者审核另计。

## Out of Scope

其余 UI 文件仍可通过 make ui-test 运行。暂不更改页面、现有测试等待时间和分支保护设置。
