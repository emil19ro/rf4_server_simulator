# 打包与 OFCL 嵌入

rf4ss 的 GitHub Release 和 Preview 工作流会自动下载对应通道的最新 OFCL Windows 客户端包，并把客户端工具嵌入服务端 zip。

## 入口与受众

不要把源码仓库里的开发脚本当成玩家发布包：

| 场景 | 入口 | 说明 |
| --- | --- | --- |
| 玩家运行 Windows 完整包 | `启动服务器.cmd` | 启动、初始化并监管服务端与控制中心；不会登录游戏。 |
| 玩家进入游戏 | `加入服务器.cmd` | 调用 OFCL `RF4 开源版启动器.exe`，准备证书、hosts、游戏会话并启动客户端。 |
| 玩家管理后台 | `http://127.0.0.1:9500/admin/` | 通过完整包内 OFCL launcher 的代理进入，不单独使用 8080。 |
| 源码开发者启动服务端 | `start-server.cmd` | 需要 Go 1.27.3+；不包含 OFCL。 |
| 源码开发者生成仅服务端包 | `package-server.cmd` | 生成 `bin/` + `tools/` 的开发包；不能替代完整玩家包。 |

旧名 `一键启动服务端.cmd`、`一键打包服务端.cmd` 已分别更名为 `start-server.cmd`、`package-server.cmd`。

## 发布流程

1. `fetch-ofcl-release.sh` 读取 `OpenFisherCommunity/OFCL`：
   - 正式版选择最新 `v*` stable；
   - Preview 选择最新 `preview-*` prerelease。
2. 校验并解压 OFCL 包，确认包含 `bin/launcher.exe`、`bin/RF4 开源版启动器.exe` 和 `bin/join-config-key.exe`。
3. 生成 `certs/join-config.key`，并据此写出本机可信的 `bin/join.json`；默认预填玩家账号 `player`，密码仍由用户在登录器输入。
4. 把 OFCL 程序、`README-OFCL.md`、许可证和客户端说明放入 rf4ss 发布 stage。
5. 用同一份 `stage-windows-quickstart.sh` 生成 `快速开始.txt` 与 `启动服务器.cmd`，再生成 `加入服务器.cmd`、`ofcl-package.json` 和完整 rf4ss zip。

打包必须配置仓库 secret `OFCL_RELEASE_TOKEN`。这是读取私有 OFCL 仓库 Release 所需的令牌；普通 `GITHUB_TOKEN` 只对当前仓库有效。

## 完整包布局

完整包的文件落点、发布必需生成物与红线统一由
[打包与部署规范](packaging-and-deploy.md) 维护，本文不重复抄写（两边各写一份必然漂移）。
本节只说明**本流水线负责产出其中哪些部分**：

- `启动服务器.cmd`、`快速开始.txt`：`.github/scripts/stage-windows-quickstart.sh`
- `加入服务器.cmd`、`bin/join.json`、`certs/join-config.key`、`ofcl-package.json`：
  `tools/stage_ofcl_package.py`
- `config.yaml`、`certs/server.{crt,key}`、`version.json`、`发布说明.md`：
  `build-release.sh` / `build-preview.sh`
- `README.md`、`LICENSE`、`docs/*.md`、`server_data/`：`tools/stage_preview.py`

## 源码构建

`build.ps1`、`tools/build.ps1`、`make build` 和 `package-server.cmd` 只构建 rf4ss 服务端程序。`tools/package-server.ps1` 生成的仅服务端包会采用以下布局，启动脚本也不再要求目标机器安装 Go：

```text
server-<version>/
├── start-server.cmd
├── bin/
├── tools/start-server.ps1
├── config.example.yaml
└── server_data/
```

正式发布包和 Preview 必须由对应工作流生成，不能把 OFCL 源码复制回本仓库。本地只拿到上述服务端包时，玩家不会得到 `launcher.exe`、`RF4 开源版启动器.exe`、`join.json`、`快速开始.txt` 或 `加入服务器.cmd`。

本地需要完整包时，也可以按 [部署指南](deploy.md) 的「从两份源码组装可运行目录」使用 `tools/run-local.ps1`，把同级的 OFCL 检出与服务端组装成可运行目录。该脚本走的是与发布工作流相同的 `package-server.ps1 -OFCLZip` → `stage_ofcl_package.py` 路径。

`tools/package-server.ps1 -NoBuild` 不编译任何东西，只把本仓库 `bin\` 里现有的服务端程序复制进产物，供没有 Go 工具链的机器装配用；此时 `build-manifest.json` 的 `build_mode` 为 `reuse-bin`，`reused_bin` 记录来源目录，`version`/`git_commit` 也不再代表这些二进制的真实构建身份。
