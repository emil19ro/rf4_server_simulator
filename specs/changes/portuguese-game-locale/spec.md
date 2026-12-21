# 账号偏好支持巴西葡萄牙语

Status: done

## Problem Statement

玩家在客户端 4.0.25034 里只有部分地区能看到 Português (Brasil)。地区 `CN` 的语言菜单只有 English、简体中文和繁體中文。网关目前把 `pt` / `pt-BR` 当成未知语言拒绝，登录继续返回服主默认地区。RF4 Hub 管理的本地环境默认地区是 `CN`，因此巴西玩家进服后游戏保持英语或中文，也无法在游戏设置里改成葡萄牙语。

## Solution

玩家在登录器选择葡萄牙语并启动游戏后，网关把该账号的游戏地区记为 `EN`，登录和续登都返回 `EN`。客户端在这个地区会列出 Português (Brasil)。服主默认地区、公共配置和服务端聊天语言保持不变。

## User Stories

1. 作为使用葡萄牙语的玩家，我希望选择葡萄牙语后进服仍能打开 Português (Brasil)，以便把游戏界面改成巴西葡萄牙语。
2. 边界：同一服务器上其他账号仍可保留俄语、英语或中文地区；显式地区参数继续优先于语言推测；未知语言仍被拒绝。
3. 边界：旧客户端只上报 `pt-BR` 且没有账号偏好时，登录回退到能显示葡萄牙语的地区，而不是默认 `CN`。

## Implementation Decisions

- 修改 `internal/gateway` 的账号语言偏好映射：`pt`、`pt-BR`、`pt-PT` 对应语言标签 `pt-BR` 和客户端地区 `EN`。
- 不新增登录 XML 字段，不改表结构。地区仍只返回客户端已知常量。
- `PT` 不是当前登录器接受的游戏地区，因此不把葡萄牙语映射到 `PT`。
- 显式 `game_region` 仍然优先。强制 `CN` 时，客户端语言菜单继续由 `CN` 决定。
- 回滚代码即可；已保存的 `pt-BR/EN` 偏好在旧版本仍会因 `EN` 是有效地区而解析为 `en-GB/EN`，登录继续返回 `EN`，不会自动回到 `CN`。

## Testing Decisions

- 单元：`clientLocale` 对 `pt-BR` 返回 `pt-BR`/`EN`。
- 行为：真实临时 SQLite 与 `/api/join-session`、`/login.php`、`/login_token.php`。选择 `pt-BR` 后登录和续登返回 `EN`；另一账号不受影响。
- 回滚后，旧网关会重新拒绝新登录器提交的 `game_locale=pt` / `pt-BR`（HTTP 400）；已保存的 `pt-BR/EN` 偏好仍解析为 `EN`。没有账号偏好、只上报 `pt-BR` / `PT` 的旧客户端则回退到 `CN`。

## Out of Scope

- 不改游戏资源，不自动替玩家在客户端设置里点选 Português (Brasil)。
- 不改服务端聊天语言；聊天仍由 `gateway.language` / `gateway.region` 决定。
- 不把世界默认地区从 `CN` 改成 `EN`。

## Further Notes

- [事实] 客户端 4.0.25034 在地区 `CN` 的语言菜单只有 English、简体中文、繁體中文；`EN` 会列出 Português (Brasil)。
- [事实] 登录器接受的地区常量不含 `PT`，提交 `PT` 会失败。
- [事实] 本地用更新后的 Hub 与网关启动后，游戏设置中出现 Português (Brasil)，切换后界面为巴西葡萄牙语。
