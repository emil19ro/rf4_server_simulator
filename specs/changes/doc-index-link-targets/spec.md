# 文档索引按链接目标核对

Status: done

## Problem Statement

原有 doc-index 规则在索引全文查找文件名。最小仓库里只登记打包部署文档，
文件名 `packaging-and-deploy.md` 就能让漏登的 `deploy.md` 通过检查。
读者仍然无法从索引打开部署指南。

## Solution

逐个核对文档目录顶层的 Markdown 文件与索引正文中的行内链接目标。
保留 README 自身的豁免，缺少链接时仍报告原规则和文件路径。

## User Stories

- 维护者删除短文件名对应的链接时，即便长文件名仍在索引中，也能发现遗漏。
- 作者可使用相对路径、锚点和标题，并在同一行展示代码示例和正式链接。

## Implementation Decisions

沿用现有行内链接格式和路径解析约定，分别以文档目录和仓库根为起点核对完整路径。
图片、转义的链接、行内代码、反引号或波浪线围栏及 HTML 注释均不算登记。
只在索引规则中识别这些边界，保持其他规则的扫描范围不变。

## Testing Decisions

用临时仓库复现长短文件名相互遮蔽，覆盖相对路径、代码和注释的正反例。
运行 `go test ./internal/doccheck` 和 `go run ./tools/doccheck` 复核仓库现有索引。

## Out of Scope

不引入 Markdown 解析依赖，不处理引用式链接、跨行行内代码或嵌套 Markdown 语法。
不更改 CI 配置或其他文档规则。
