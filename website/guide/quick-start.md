---
title: 快速开始
description: 使用 Windows 完整包运行 RF4 单机模拟器
---

# 快速开始

Windows 完整包不需要安装 Go，也不需要自行编译。它包含服务端、OFCL 登录器与控制中心，以及本机可信配置。发布包根目录的 `快速开始.txt` 是该版本唯一的新手操作顺序。

## 1. 下载并解压

前往 [Releases](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest)，下载文件名以 `windows-amd64.zip` 结尾的发布包，并完整解压。

::: warning 不要下载源码包
请选择构建好的 Windows ZIP，不要选择 `Source code`。
:::

## 2. 准备客户端

准备版本为 **4.0.25034** 的客户端。不要把完整包和仓库源码包混用；普通玩家只需要解压后的 Windows ZIP。

## 3. 启动本地服务

双击 `启动服务器.cmd`，或运行：

```powershell
bin\launcher.exe
```

打开 `http://127.0.0.1:9500/`，等待 `seed`、`gameserver`、`gateway` 和 `admin` 就绪。首次运行会自动初始化本地数据库。

这个入口只负责服务端、日志、hosts 切换和管理后台，不会替你完成游戏登录。

## 4. 登录并启动游戏

双击 `加入服务器.cmd`，或运行：

```powershell
bin\RF4 开源版启动器.exe
```

本地游玩填写 `127.0.0.1:443`。账号优先用管理后台「玩家账号」里建的那个；账号库未命中时 `gateway.login_account` / `login_password`（模板默认 `player` / `player123`）作为兼容账号仍可登录，开放到局域网前必须改掉。局域网联机则填写服主提供的地址。登录器会校验服务端配置，准备证书、hosts 和游戏会话，然后启动客户端；Windows 弹出 UAC 时请允许。首次未自动找到客户端时，请按提示选择 `rf4_x64.exe`。

## 5. 管理后台

从控制中心进入 `http://127.0.0.1:9500/admin/`。Windows 完整包的默认管理员为 `admin` / `admin123`。修改默认管理员、玩家密码或端口后，需要重启服务端。

## 常见问题

### 客户端无法登录

先在 `加入服务器.cmd` 中运行诊断，检查服务器地址、443 和 9341 端口，以及它生成的 hosts、证书和日志状态。

### 服务没有就绪

查看控制中心日志和仓库根目录下的 `logs/`。如果启动器被其他进程覆盖，可以在 `/api/status` 中检查运行中的构建版本和检出路径。

### 预览版升级后数据异常

先停止所有服务，再从备份恢复 `data/`、`config.yaml` 和 `certs/`。不要用空数据库覆盖已有存档。

## 下一步

- [部署方式](./deployment.md)
- [管理后台](../gameplay/admin.md)
- [完整部署文档](https://github.com/OpenFisherCommunity/rf4_server_simulator/blob/main/docs/deploy.md)
