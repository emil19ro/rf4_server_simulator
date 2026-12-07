#!/usr/bin/env bash
# Download the newest OFCL Windows package for the requested release channel.
set -euo pipefail

CHANNEL="${1:-}"
OUT_ZIP="${2:-}"
if [[ "${CHANNEL}" != "stable" && "${CHANNEL}" != "preview" ]]; then
  echo "usage: $0 <stable|preview> <output.zip>" >&2
  exit 2
fi
if [[ -z "${OUT_ZIP}" ]]; then
  echo "usage: $0 <stable|preview> <output.zip>" >&2
  exit 2
fi

REPO="${OFCL_REPOSITORY:-OpenFisherCommunity/OFCL}"
TOKEN="${OFCL_RELEASE_TOKEN:-${GH_TOKEN:-}}"
if [[ -z "${TOKEN}" ]]; then
  echo "OFCL_RELEASE_TOKEN is required to read ${REPO} releases" >&2
  exit 2
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
mkdir -p "$(dirname "${OUT_ZIP}")"

API="https://api.github.com/repos/${REPO}"
AUTH=(-H "Authorization: Bearer ${TOKEN}" -H "Accept: application/vnd.github+json")
if [[ "${CHANNEL}" == "stable" ]]; then
  curl -fsSL --retry 3 "${AUTH[@]}" "${API}/releases/latest" > "${TMP}/releases.json"
else
  curl -fsSL --retry 3 "${AUTH[@]}" "${API}/releases?per_page=100" > "${TMP}/releases.json"
fi

python3 "${ROOT}/tools/select_ofcl_release.py" "${CHANNEL}" "${TMP}/releases.json" > "${TMP}/selected.json"
readarray -t SELECTED < <(python3 - "${TMP}/selected.json" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as f:
    d = json.load(f)
for key in ("release_tag", "asset_name", "asset_api_url", "browser_download_url", "published_at"):
    print(d.get(key) or "")
PY
)
RELEASE_TAG="${SELECTED[0]}"
ASSET_NAME="${SELECTED[1]}"
ASSET_API_URL="${SELECTED[2]}"
BROWSER_URL="${SELECTED[3]}"
PUBLISHED_AT="${SELECTED[4]}"

curl -fsSL --retry 3 \
  -H "Authorization: Bearer ${TOKEN}" \
  -H "Accept: application/octet-stream" \
  "${ASSET_API_URL}" -o "${OUT_ZIP}"
unzip -tq "${OUT_ZIP}" >/dev/null
SHA256="$(sha256sum "${OUT_ZIP}" | awk '{print $1}')"

python3 - "${TMP}/ofcl-release.json" "${CHANNEL}" "${RELEASE_TAG}" "${ASSET_NAME}" "${BROWSER_URL}" "${SHA256}" "${PUBLISHED_AT}" <<'PY'
import json, sys
path, channel, tag, asset, url, sha, published = sys.argv[1:8]
with open(path, "w", encoding="utf-8") as f:
    json.dump({
        "schema": 1,
        "channel": channel,
        "release_tag": tag,
        "asset_name": asset,
        "browser_download_url": url,
        "sha256": sha,
        "published_at": published,
    }, f, ensure_ascii=False, indent=2)
    f.write("\n")
PY
cp "${TMP}/ofcl-release.json" "$(dirname "${OUT_ZIP}")/ofcl-release.json"

if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
  {
    echo "package_path=${OUT_ZIP}"
    echo "release_tag=${RELEASE_TAG}"
    echo "asset_name=${ASSET_NAME}"
    echo "sha256=${SHA256}"
    echo "published_at=${PUBLISHED_AT}"
  } >> "${GITHUB_OUTPUT}"
fi
echo "OFCL ${CHANNEL}: ${RELEASE_TAG} / ${ASSET_NAME}"
echo "sha256 ${SHA256}"
