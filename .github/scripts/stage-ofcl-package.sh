#!/usr/bin/env bash
# Extract an OFCL client package into an rf4ss release stage and make it trusted
# by the local server shipped in the same zip.
set -euo pipefail

OFCL_ZIP="${1:-}"
STAGE="${2:-}"
if [[ -z "${OFCL_ZIP}" || -z "${STAGE}" ]]; then
  echo "usage: $0 <OFCL-windows-amd64.zip> <server-stage>" >&2
  exit 2
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
exec python3 "${ROOT}/tools/stage_ofcl_package.py" "${OFCL_ZIP}" "${STAGE}"
