#!/usr/bin/env bash
set -euo pipefail

COMMIT_SHA="${1:-}"
if [[ ! "${COMMIT_SHA}" =~ ^[0-9a-f]{40}$ ]]; then
  echo "usage: $0 <40-character-commit-sha>" >&2
  exit 2
fi
RF4HUB_PACKAGE="${RF4HUB_PACKAGE:-${2:-}}"
if [[ "${RF4SS_CORE_ONLY:-0}" != 1 && ! -f "${RF4HUB_PACKAGE}" ]]; then
  echo "RF4HUB_PACKAGE is required (argument 2 or environment)" >&2
  exit 2
fi

SHORT_SHA="${COMMIT_SHA:0:7}"
BUILD_TS="$(date -u +%Y%m%dT%H%M%SZ)"
BUILD_NUM_TS="$(date -u +%Y%m%d%H%M%S)"
VERSION="preview-${BUILD_TS}-${SHORT_SHA}"
CHANNEL=preview
source "$(dirname "${BASH_SOURCE[0]}")/build-distribution.sh"
