# RF4SS request and session extension hooks

Status: draft

## 目标

为扩展提供稳定的主服接桩边界，让扩展可以参与请求准入、请求成功通知和会话生命周期观察。核心只提供通用数据，不解释 OFCM、Mod 或业务命令。

## 行为

- `SetRequestHook` 安装一个可选请求 hook。
- `BeforeRequest` 在请求回执抢占和正常 handler 执行前调用。
- hook 返回零值时放行。`Reject` 为真时返回标准失败信封，不执行 handler，也不落成功回执。
- `Body` 非空时替换请求 body，并重新解码 `Ctx.Tree` 后再进入正常分发。
- handler 成功完成且请求回执已发送或 fire-and-forget 已执行后调用 `AfterRequest`。失败执行、回执冲突、回执落库失败和回执重放不调用它。
- `SetSessionObserver` 安装一个可选会话观察器。OPEN 初始化完成后调用 `OnSessionOpened`，会话第一次关闭时调用 `OnSessionClosed`。
- `SessionInfo.Metadata` 是深拷贝，观察器不能修改会话保存的 OPEN 元数据。

## 兼容性

- 没有安装 hook 或观察器时，原版请求、回执、OPEN、DATA、CLOSE 和保活行为不变。
- 不增加端口、数据库表或客户端协议字段。
- hook 的业务策略和命令识别留在扩展侧，RF4SS 不内置 OFCM 规则。

## 验证

- 请求 hook 覆盖 body 重写、正常分发和成功通知。
- 会话观察器覆盖 OPEN/CLOSE 通知和元数据深拷贝。
- 运行 `go test ./...`、`go vet ./...`、`go build ./...` 和 `git diff --check`。
