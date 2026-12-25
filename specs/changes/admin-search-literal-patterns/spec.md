# 后台搜索按字面匹配特殊字符

Status: done

## Problem Statement

管理员搜索带下划线的物品编号或含百分号的名称时，SQLite 把部分字符当作通配符，导致无关条目进入结果。

## Solution

物品目录、鱼池、饵料偏好和玩家列表均按输入文字查找子串，保留原有的翻译搜索、排序与数量限制。

## User Stories

1. 管理员输入下划线时，只匹配包含下划线的记录。
2. 百分号和反斜杠可作为普通文字搜索，空查询和玩家 UID 精确匹配保持原行为。

## Implementation Decisions

在 `internal/admin` 中统一转义反斜杠、百分号和下划线，各查询通过绑定参数和显式的 LIKE ESCAPE 子句执行。精确查找和翻译查找沿用原始输入。无表结构变化，回退代码即可恢复旧行为。

## Testing Decisions

`TestLikePatternEscapesWildcards` 检查特殊字符组合。`TestCatalogItemsSearchTreatsWildcardsLiterally` 用实际 SQLite 和 HTTP 请求对比普通搜索与特殊字符搜索，撤销查询改动后会返回额外商品。

## Out of Scope

不修改接口字段、权限、固定 SQL 模式或前端筛选方式。
