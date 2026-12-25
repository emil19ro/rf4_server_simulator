# 认证握手包的长度检查

Status: done

## Problem Statement

网关收到不完整的认证数据时，包头中的长度与固定头长相加可能溢出，导致解析函数在读取令牌时越界。

## Solution

解析器在读取令牌前确认缓冲区包含完整数据。长度不合法或数据不足时，按已有约定返回解析未成功。

## User Stories

1. 玩家使用现有客户端首次连接或重连时，合法令牌的处理方式保持不变。
2. 网关收到长度异常的握手数据时，解析器无需依靠外层异常恢复。

## Implementation Decisions

在 `internal/proto.TryParseAuthPacket` 中以 uint64 计算总长度，验证后再转换为切片索引。保留客户端 4.0.25034 的握手格式、兼容令牌规则和既有返回值。无数据迁移，可直接回退。

## Testing Decisions

包级测试 `TestTryParseAuthPacketRejectsWrappedTokenLen` 验证长度异常时解析失败且不越界，回退长度检查会使测试失败。已有新旧令牌格式测试覆盖正常解析路径。

## Out of Scope

不改变认证策略、网关读超时、命令响应或客户端字段。
