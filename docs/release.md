# 打包与 OFCL 嵌入

rf4ss 的 GitHub Release 和 Preview 工作流会自动下载对应通道的最新 OFCL Windows 客户端包，并把客户端工具嵌入服务端 zip。

## 发布流程

1. `fetch-ofcl-release.sh` 读取 `OpenFisherCommunity/OFCL`：
   - 正式版选择最新 `v*` stable；
   - Preview 选择最新 `preview-*` prerelease。
2. 校验并解压 OFCL 包，确认包含 `bin/launcher.exe`、`bin/join.exe` 和 `bin/join-config-key.exe`。
3. 生成 `certs/join-config.key`，并据此写出本机可信的 `bin/join.json`。
4. 把 OFCL 程序、`README-OFCL.md`、许可证和客户端说明放入 rf4ss 发布 stage。
5. 生成 `加入服务器.cmd`、`ofcl-package.json` 和完整 rf4ss zip。

打包必须配置仓库 secret `OFCL_RELEASE_TOKEN`。这是读取私有 OFCL 仓库 Release 所需的令牌；普通 `GITHUB_TOKEN` 只对当前仓库有效。

## 完整包布局

```text
rf4_server_simulator-<version>-windows-amd64/
├── 启动服务器.cmd
├── 加入服务器.cmd
├── bin/
│   ├── seed.exe
│   ├── gameserver.exe
│   ├── gateway.exe
│   ├── admin.exe
│   ├── launcher.exe          # OFCL
│   ├── join.exe              # OFCL
│   ├── join-config-key.exe   # OFCL
│   └── join.json             # 本机服务端可信配置
├── certs/
│   ├── server.crt
│   ├── server.key
│   └── join-config.key
├── config.yaml
├── ofcl-package.json
└── ...
```

## 源码构建

`build.ps1`、`tools/build.ps1` 和 `make build` 只构建 rf4ss 服务端程序。完整客户端嵌入由 Release/Preview 工作流完成；本地需要完整包时，应使用相应工作流产物，不要把 OFCL 源码复制回本仓库。
