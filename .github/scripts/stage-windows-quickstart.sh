#!/usr/bin/env bash
set -euo pipefail

STAGE="${1:-}"
VERSION="${2:-}"
COMMIT_SHA="${3:-}"
CHANNEL="${4:-}"
if [[ -z "${STAGE}" || -z "${VERSION}" || -z "${COMMIT_SHA}" ]]; then
  echo "usage: $0 <stage-dir> <version> <commit-sha> <stable|preview>" >&2
  exit 2
fi
if [[ "${CHANNEL}" != "stable" && "${CHANNEL}" != "preview" ]]; then
  echo "channel must be stable or preview" >&2
  exit 2
fi

mkdir -p "${STAGE}"

channel_note=""
if [[ "${CHANNEL}" == "preview" ]]; then
  channel_note="
   - 这是 Preview 包，基于 main 当前提交构建，仅供测试。
   - 更新前请备份 data、config.yaml 和 certs。"
fi

cat > "${STAGE}/快速开始.txt" <<EOF
rf4_server_simulator ${VERSION} 快速开始

Commit: ${COMMIT_SHA}
支持客户端版本：4.0.25034

这是 Windows 完整包，不需要安装 Go，也不需要自行编译。

1. 启动本地服务
   双击“启动服务器.cmd”（等价于运行 bin\launcher.exe）。
   等待控制中心就绪：http://127.0.0.1:9500
   这个窗口只负责初始化、启动和监管服务端，不会替你登录游戏。

2. 进入游戏
   双击“加入服务器.cmd”（等价于运行 bin\join.exe）。
   - 本地游玩：服务器填 127.0.0.1:443，默认账号 player，默认密码 player123。
   - 局域网联机：切换到局域网模式，填写服主提供的服务器地址。
   登录器会校验服务端配置、准备证书与 hosts，并启动游戏。
   如果 Windows 弹出 UAC 授权提示，请允许后继续。
   首次如果未自动找到游戏客户端，请按提示选择 rf4_x64.exe。

3. 管理服务端
   在控制中心打开管理后台：http://127.0.0.1:9500/admin/
   默认管理员：admin / admin123
   如果修改了 config.yaml 中的账号、密码或端口，请重启服务端后再登录。

4. 常见问题
   - 首次启动会自动创建 data 目录并导入 server_data，请等待初始化完成。
   - “启动服务器”和“加入服务器”是两个入口：前者管服务，后者登录并启动游戏。
   - 不要重复运行多个 launcher，也不要手动再启动 seed/gameserver/gateway/admin。
   - 遇到连接问题，在“加入服务器”中运行诊断并查看生成的报告。
   - 不要上传或分享 config.yaml、certs、data。${channel_note}
EOF

printf '%s\r\n' \
  '@echo off' \
  'setlocal' \
  'chcp 65001 >nul' \
  'cd /d "%~dp0"' \
  'if not exist "bin\launcher.exe" (' \
  '  echo [错误] 找不到 bin\launcher.exe，请确认已完整解压 Windows 发布包。' \
  '  pause' \
  '  exit /b 1' \
  ')' \
  'start "" "bin\launcher.exe"' \
  > "${STAGE}/启动服务器.cmd"
