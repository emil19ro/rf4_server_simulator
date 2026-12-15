#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
STAGE_SCRIPT="${ROOT}/.github/scripts/stage-windows-quickstart.sh"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT

COMMIT_SHA=0123456789abcdef0123456789abcdef01234567

check_case() {
  local channel="$1"
  local stage="${TMP}/${channel}"

  bash "${STAGE_SCRIPT}" "${stage}" test-version "${COMMIT_SHA}" "${channel}"

  local quickstart="${stage}/快速开始.txt"
  local launcher_cmd="${stage}/启动服务器.cmd"
  [[ -f "${quickstart}" ]]
  [[ -f "${launcher_cmd}" ]]

  grep -Fq "rf4_server_simulator test-version 快速开始" "${quickstart}"
  grep -Fq "Commit: ${COMMIT_SHA}" "${quickstart}"
  grep -Fq "服主在后台给你建的玩家账号" "${quickstart}"
  # 默认账号口径必须说清「兼容账号仍可登录 + 上线前改掉」，
  # 否则服主会以为默认账号已失效而不去改 login_password。
  grep -Fq "login_password" "${quickstart}"
  grep -Fq "仍然可以登录" "${quickstart}"
  grep -Fq "上线前必须改掉" "${quickstart}"
  # OFCL #31 合入后，启动器冷启动迁移前会做整份 data 快照；
  # 只有库损坏报错才清理旁路并重试一次，仍失败则回滚。
  grep -Fq 'data\backups\data-' "${quickstart}"
  grep -Fq "备份失败会中止迁移" "${quickstart}"
  grep -Fq "自动重试一次" "${quickstart}"
  grep -Fq "仍失败会从快照回滚" "${quickstart}"
  grep -Fq "不要手工删" "${quickstart}"
  grep -Fq "不会无条件删 WAL" "${quickstart}"
  if grep -Fq "不会替你备份或回滚" "${quickstart}"; then
    echo "quickstart 仍声称启动器不备份/回滚，与 OFCL #31 合入后的行为冲突: $(grep -n '不会替你备份或回滚' "${quickstart}")" >&2
    return 1
  fi
  # logs 不在发布包里，必须标注「不随包」。
  grep -Fq "不随包" "${quickstart}"
  grep -Fq "发布包必需，勿删" "${quickstart}"
  grep -Fq "不要分享 data" "${quickstart}"
  grep -Fq "先复制再启动新版" "${quickstart}"
  grep -Fq "bin\RF4 开源版启动器.exe" "${quickstart}"
  grep -Fq "http://127.0.0.1:9500/admin/" "${quickstart}"
  grep -Fq "rf4_x64.exe" "${quickstart}"
  grep -Fq 'if not exist "bin\launcher.exe"' "${launcher_cmd}"
  grep -Fq 'start "" "bin\launcher.exe"' "${launcher_cmd}"

  # 启动脚本必须是 CRLF：Windows 双击 cmd 时，LF-only 的批处理在部分版本上会
  # 被逐行误解析。用 tr 数字节而不用 awk 的 /\r$/：awk 以文本模式读文件时会在
  # 记录分隔处吞掉 CR，`sub(/\r$/)` 永远不命中（`sub(/r$/)` 反而会命中以 r
  # 结尾的行），断言恒为假红。tr 按字节数，不受行处理影响。
  local lines cr
  lines="$(tr -cd '\n' < "${launcher_cmd}" | wc -c | tr -d ' ')"
  cr="$(tr -cd '\r' < "${launcher_cmd}" | wc -c | tr -d ' ')"
  [[ "${lines}" -eq "${cr}" ]]

  if [[ "${channel}" == "preview" ]]; then
    grep -Fq "这是 Preview 包" "${quickstart}"
  else
    ! grep -Fq "这是 Preview 包" "${quickstart}"
  fi
}

check_case stable
check_case preview
echo "stage-windows-quickstart: stable/preview ok"
