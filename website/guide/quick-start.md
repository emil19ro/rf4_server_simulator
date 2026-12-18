---
title: 快速开始
description: 使用 Windows 完整包运行 RF4 单机模拟器
---

# 快速开始

1. 下载 [RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB/releases/latest)，解压桌面包并打开 RF4Hub.exe。
2. 选择包含 rf4_x64.exe 的 4.0.25034 游戏目录，由 Hub 匹配服务，或导入原始服务 ZIP。
3. 新建环境并点击「启动游戏」。使用玩家账号登录，管理账号只用于后台。
4. 联机时，房主选择纯净环境，点击「局域网联机 → 开启局域网服务」，在后台建号并复制邀请。客人选择「新手与联机指引 → 加入朋友」并粘贴邀请，无需开服。

## 5. 管理后台

从控制中心进入 `http://127.0.0.1:9500/admin/`。Windows 完整包的默认管理员为 `admin` / `admin123`。修改默认管理员、玩家密码或端口后，需要重启服务端。

## 常见问题

### 客户端无法登录

先在 RF4 Hub 中运行诊断，检查服务器地址、443 和 9341 端口，以及它生成的 hosts、证书和日志状态。

### 服务没有就绪

查看控制中心日志和仓库根目录下的 `logs/`。如果启动器被其他进程覆盖，可以在 `/api/status` 中检查运行中的构建版本和检出路径。

### 预览版升级后数据异常

先停止所有服务，再从备份恢复 `data/`、`config.yaml` 和 `certs/`。不要用空数据库覆盖已有存档。

## 下一步

- [部署方式](./deployment.md)
- [管理后台](../gameplay/admin.md)
- [完整部署文档](https://github.com/OpenFisherCommunity/rf4_server_simulator/blob/main/docs/deploy.md)
