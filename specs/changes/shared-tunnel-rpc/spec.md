# Shared tunnel RPC and event extension points

Status: in-progress

## Purpose

让网关与主服扩展复用同一条已认证的 RF4 隧道传递 RPC 和服务器事件。扩展不再复制
TunnelManager 读循环、请求匹配、连接代际和停机处理。

## Behavior

- 新增可选的 RPC request/response 与 server-event 记录类型。没有安装扩展时，核心继续
  忽略这些记录，OPEN、DATA、CLOSE 和保活行为不变。
- `TunnelManager.RequestRPC` 负责请求编号、并发同 ID 匹配、隧道断开和调用方取消。
- `TunnelManager.SetServerEventSink` 只接收格式完整的服务器事件，sink panic 不得带走
  隧道读循环。
- gameserver 提供 `SetRPCExecutor`，在独立 goroutine 执行请求并返回 JSON 结果。执行器
  是可选的，核心不解释方法名和 payload。
- RPC 与事件复用现有 PSK 隧道，不新增监听端口、数据库表或客户端协议字段。

## Compatibility

OFCM 可以删除自己的 `ofcm_tunnel.go`、RPC 记录常量和 gameserver 隧道分发补丁，保留
内容策略和业务执行器。迁移先在干净 RF4SS checkout 上验证，再更新 overlay pin。

## Testing Decisions

测试覆盖并发同 ID 请求、单个调用取消不影响重试、服务器事件 sink、无执行器错误和
隧道关闭唤醒等待者。
