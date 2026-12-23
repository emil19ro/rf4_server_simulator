#!/usr/bin/env bash
# 打包正式 Release（与 build-preview.sh 同款流程，版本号取 v* tag）。
# 用法: build-release.sh <tag> <40-character-commit-sha>
set -euo pipefail

TAG="${1:-}"
COMMIT_SHA="${2:-}"
if [[ ! "${TAG}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "usage: $0 <vX.Y.Z tag> <40-character-commit-sha>" >&2
  exit 2
fi
if [[ ! "${COMMIT_SHA}" =~ ^[0-9a-f]{40}$ ]]; then
  echo "usage: $0 <vX.Y.Z tag> <40-character-commit-sha>" >&2
  exit 2
fi
RF4HUB_PACKAGE="${RF4HUB_PACKAGE:-${3:-}}"
if [[ "${RF4SS_CORE_ONLY:-0}" != 1 && ! -f "${RF4HUB_PACKAGE}" ]]; then
  echo "RF4HUB_PACKAGE is required (argument 3 or environment)" >&2
  exit 2
fi

SHORT_SHA="${COMMIT_SHA:0:7}"
BUILD_NUM_TS="$(date -u +%Y%m%d%H%M%S)"
BUILD_TS="$(date -u +%Y%m%dT%H%M%SZ)"
VERSION="${TAG}"
CHANNEL=stable
source "$(dirname "${BASH_SOURCE[0]}")/build-distribution.sh"
