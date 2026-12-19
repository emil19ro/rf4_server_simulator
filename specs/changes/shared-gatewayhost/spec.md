# Shared gateway host

Status: in-progress

## Purpose

统一网关进程的资源装配和生命周期，让原版 gateway 与 OFCM 等扩展复用同一套登录 HTTPS、realtime TCP、隧道和 SQLite 运行时。

## Behavior

- `internal/gatewayhost.Run` 负责观测端口、数据库迁移、TLS 证书、登录服务、realtime 服务和隧道管理器的创建与关闭。
- `Hooks.AfterMigrate` 在数据库迁移完成后执行，供扩展安装表和默认数据。
- `Hooks.Configure` 在所有服务构建完成且开始监听前执行，可通过 `Runtime.Login.SetHTTPExtension` 把扩展挂到现有 HTTPS 登录端口。
- `Runtime.Ready` 在所有客户端服务和观测服务进入就绪状态后关闭。扩展可以在 `Configure` 中启动等待 goroutine，并同时监听 hook context 的取消，避免在存档修复完成前对外提供自己的活动接口。
- `Hooks.AfterReady` 在服务已启动、`Runtime.Ready` 关闭前执行，适合需要完整运行时的扩展启动。返回错误会进入同一条网络、扩展和数据库清理路径。
- 扩展返回的清理函数在网络服务停止后、数据库关闭前执行一次。
- 原版 `cmd/gateway` 保持零配置扩展行为，协议、端口和响应格式不变。

## Compatibility

此变更只抽取进程内装配，不新增端口，不改变客户端协议，不修改数据库表结构。扩展可以通过 hook 共享登录端口，避免 OFCM 另起登录服务。
