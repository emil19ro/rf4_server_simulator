# rf4_server_simulator

[English](README.en.md) · [Русский](README.ru.md) · [日本語](README.ja.md) · [Français](README.fr.md)

**[OpenFisherCommunity](https://github.com/OpenFisherCommunity) 维护的俄罗斯钓鱼 4（RF4）本地服务端模拟器。**

从选饵配竿、抛投搏鱼到交咖啡厅订单、做资格任务、收集奖杯，进度保存在自己的电脑上。你可以单人游玩，也可以在可信局域网里和朋友共用一套服务端。

[下载正式版](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) · [体验预览版](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases) · [快速开始](#快速开始) · [交流社区](#交流社区) · [在线文档](https://openfishercommunity.github.io/rf4_server_simulator/) · [文档中心](docs/README.md)

> 请自备 **RF4 4.0.25034** 客户端。项目免费开源，不提供游戏本体。维护者不售卖服务端、整合包或安装服务，也不接受充值、捐款或赞助。

## 快速开始

| 我想做什么 | 选择哪个入口 |
| --- | --- |
| 在 Windows 上开一套服务 | [下载正式版完整包](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest)，已含 [OFCL](https://github.com/OpenFisherCommunity/OFCL) 控制中心和玩家启动器，无需另装 Go 或自行编译。 |
| 加入朋友的游戏 | 用完整包里的 `加入服务器.cmd`，选择局域网模式，填写服主提供的地址、端口和玩家账号。加入者不用启动本地服务。 |
| 分开管理纯净版和 Mod 版 | 用 [RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB/releases/latest) 建立独立环境，管理组件、搭配和存档。Hub 可以代为准备服务端。 |

### Windows 完整包

1. 在发布页的 Assets 中下载以 `-windows-amd64.zip` 结尾的文件，完整解压。`Source code` 是源码。具体步骤以随包的 `QuickStart.txt` 为准。
2. 服主双击 `Start-Server.cmd`，等待首次初始化和[控制中心](http://127.0.0.1:9500/)就绪。这个入口负责管理服务。要在同一台电脑上玩，还需执行第 4 步。
3. 完整包的默认管理员为 `admin` / `admin123`，仅供本机首次设置。从[管理后台](http://127.0.0.1:9500/admin/)的「玩家账号」给每位玩家建号。管理账号和游戏账号分开使用。**开放到局域网之前，请修改默认管理员密码，并更改或停用 `config.yaml` 中的兼容登录账号。** [账号说明](docs/registration-and-accounts.md)
4. 玩家双击 `加入服务器.cmd`。本机填 `127.0.0.1:443`，首次按提示选择 `rf4_x64.exe`，用玩家账号登录。OFCL 会校验证书并准备 hosts 和游戏会话，Windows 可能请求授权。旧包的 `join.exe` 在新版中名为 `RF4 开源版启动器.exe`，使用 `.cmd` 入口即可。

**升级前先停服并备份。** 把新版解压到新目录，在首次启动前复制旧版完整的 `data/`，保留新版自带的 `server_data/`。不要合并两个已运行过的存档目录，也不要手动删除 `-wal` 和 `-shm` 文件。[数据与备份](docs/deploy.md#数据) · [升级与恢复](https://github.com/OpenFisherCommunity/OFCL/blob/main/docs/upgrade.md)

## 现在可以玩什么

以下是当前 `main` 分支已实现的主要玩法与功能。正式版、预览版的具体覆盖范围，请以对应的发布说明为准。

| 方向 | 已实现的玩法与功能 |
| --- | --- |
| **钓鱼与探索** | 浮钓、底钓、路亚和海钓，跨图旅行、租船、多竿与多钩钓组。从抛投、咬钩到刺鱼搏鱼，起鱼后可入护或放生。 |
| **找鱼与诱鱼** | 鱼饵偏好、天气与昼夜鱼口、水层及落点环境、鱼群分布、窝料与 PVA、大鱼狩猎、海图声呐鱼群。部分规则需在后台开启或调整。 |
| **钓具与制作** | 钓组装拆、拟饵换钩、自制引线与窝料、配方模板保存。装备载荷、耐久与搏鱼磨损，以及工坊诊断和修理。 |
| **成长与挑战** | 等级经验、技能与装备加成、升级礼物、成就、资格任务与部分活动任务、欢乐时光。 |
| **图鉴与收藏** | 渔获纪录、稀有鱼图鉴、水域奖杯、鱼种里程碑奖座。卡片掉落、卡册收集、售卡与塑封奖励。 |
| **日常与交易** | 商店购买和退货、鱼市卖鱼、咖啡厅订单、食物饮品与状态恢复、篝火、制作加工、邮件附件、房屋仓储与战利品箱。 |
| **游戏内助手** | 通过「查鱼助手」查询鱼种、鱼饵和区域建议。通过「钓具助手」选择满红不爆保护或耐力播报。 |
| **本地管理** | 启动器统一启停服务、查看日志和启动游戏。Web 后台管理角色、背包、技能、商店、鱼口、饵料规则与邮件。 |

想了解具体机制、开关和适用范围，可以继续阅读[钓鱼机制](docs/gameplay.md)、[管理控制台](docs/admin-console.md)和[文档中心](docs/README.md)。

## 近期更新

以下变化已合入 `main`。要体验尚未进入正式版的功能，请核对[预览版发布记录](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases)中的提交和版本。

- **查鱼与生态编辑** · [查鱼助手](docs/fish-query-water.md)会结合水域标记和有效渔获落点筛选推荐区域。服主可用[生态编辑器](docs/ecology-editor.md)按水域设置鱼群、深度带、偏好水深与固定热点。
- **搏鱼和钓具** · 不同鱼种的挣扎动作有了更多区别，例如狗鱼洗鳃和红点鲑打桩。竿坯磨损会影响断竿判定，工坊也可按后台设置即时完成维修。
- **账号和管理** · 管理员可以为旧存档绑定登录账号、设置限时封禁，并用多种语言搜索鱼种和饵料。搭配支持的 OFCL 版本，玩家手动选择的游戏地区会随账号恢复。

部分概率、生态和经济规则采用本地模拟，活动任务仍在补齐。其他客户端版本尚未验证。

## 社区地图与 Mod

[OFCM](https://github.com/OpenFisherCommunity/OFCM) 提供离线 Mod 框架、作者 SDK 和服务端 Overlay。Windows 完整包内置的是 OFCL 启动工具。要玩独立水域，请为客户端和服务端配齐支持 **OFCM 0.9.0** 的组件。手动构建须使用 [Overlay 锁定的上游提交](https://github.com/OpenFisherCommunity/OFCM/blob/main/server/overlay/upstream.lock.json)。

在 [RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB) 里可以预览依赖和冲突，再安装[社区作品](https://github.com/OpenFisherCommunity/OFCM/tree/main/community-mods)。额外鱼种和渔具安装后，服主可在 [Mod 投放管理中心](https://github.com/OpenFisherCommunity/OFCM/blob/main/docs/PLACEMENTS.md)指定钓区和商店。只在离线模拟环境使用可信 Mod。

## Docker 部署与源码开发

在仓库根目录，使用 Compose 启动服务端：

```sh
docker compose -f docker/compose.yaml up -d --build --wait
```

Docker 模式的管理后台地址为 `http://127.0.0.1:8080/`，客户端需另行配置和启动。平台要求、存档与接入步骤见 [Docker Compose 指南](docker/README.md)。另有 [Docker 单容器方案](DOCKER.md)，两种方案任选其一。

仓库根目录的 `start-server.cmd` 和 `package-server.cmd` 只面向源码开发者，要求 Go **1.27.3+**，产物不包含 OFCL launcher/join，不能替代 Release/Preview 的 Windows 完整包。自行编译、配置和手动启动，请阅读[部署指南](docs/deploy.md)。

## 交流社区

| 渠道 | 入口 |
| --- | --- |
| **Discord** | [组织主页上的 Discord 邀请](https://github.com/OpenFisherCommunity/.github/blob/main/profile/README.md#交流与贡献) |
| 玩法讨论 | [GitHub Discussions](https://github.com/OpenFisherCommunity/rf4_server_simulator/discussions) |
| **QQ 交流群 4** | `1134665746` |
| **QQ 交流群 5** | `1135201674` |
| QQ 交流群 1 | `379233540`（Release 标注已满） |
| QQ 交流群 2 | `225460820`（Release 标注已满） |
| QQ 交流群 3 | `1128152596`（Release 标注已满） |
| Bug 与建议 | [GitHub Issues](https://github.com/OpenFisherCommunity/rf4_server_simulator/issues) |

QQ 群信息沿用项目 Release 公布的交流群。反馈问题时，请说明发布版本、客户端版本、复现步骤，并附上已移除账号、token 和个人路径的日志或截图。

欢迎通过 Pull Request 参与开发、完善文档或补充回归测试。提交前请阅读[贡献指南](CONTRIBUTING.md)。开发入口与仓库约定见 [CLAUDE.md](CLAUDE.md)。感谢每一位贡献代码、参与测试、提交问题与帮助验证修复的朋友。

## 文档导航

- **开始游玩与部署**：[部署指南](docs/deploy.md) · [Docker Compose](docker/README.md) · [Docker 单容器](DOCKER.md)
- **玩法与管理**：[钓鱼机制](docs/gameplay.md) · [管理控制台](docs/admin-console.md) · [咖啡厅订单](docs/cafe_orders.md)
- **开发与排查**：[架构概览](docs/architecture.md) · [机制代码索引](docs/mechanism-map.md) · [调试工作流](docs/debugging-workflow.md)
- **完整目录**：[文档中心](docs/README.md)

## Star History

如果项目对你有帮助，欢迎点一颗 Star，或把它分享给同样喜欢钓鱼与开源的朋友。

<a href="https://www.star-history.com/#OpenFisherCommunity/rf4_server_simulator&amp;Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=dark" />
    <source media="(prefers-color-scheme: light)" srcset="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=light" />
    <img alt="rf4_server_simulator 的 Star 增长曲线（手绘风格）" src="https://api.star-history.com/svg?repos=OpenFisherCommunity/rf4_server_simulator&amp;type=Date&amp;theme=light" width="800" />
  </picture>
</a>

## 许可与项目定位

采用 [MIT 许可证](LICENSE)。本项目用于本地游玩、学习研究与可信局域网交流，不以私服运营或商业服务为目标。不提供游戏本体或未经授权的客户端资源。请遵守适用的法律法规、游戏服务条款及相关权利人的要求。
