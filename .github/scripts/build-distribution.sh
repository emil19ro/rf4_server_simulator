#!/usr/bin/env bash
# 仅供已校验参数的两个入口加载，直接执行时不触碰制品目录。
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  echo "use build-preview.sh or build-release.sh" >&2
  exit 2
fi
case "${CHANNEL}" in
  preview) DIST_KIND=preview; BRANCH_NOTE=$'- 分支：main\n' ;;
  stable)  DIST_KIND=release; BRANCH_NOTE="" ;;
  *) echo "unexpected channel" >&2; exit 2 ;;
esac
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "${ROOT}"
export CGO_ENABLED=0

# Optional offline tools must be either complete or absent.
OFFLINE_COUNT=0
for command in import-character local-membership local-launcher; do
  if [[ -f "cmd/${command}/main.go" ]]; then
    OFFLINE_COUNT=$((OFFLINE_COUNT + 1))
  fi
done
if [[ "${OFFLINE_COUNT}" != "0" && "${OFFLINE_COUNT}" != "3" ]]; then
  echo "incomplete offline tools: expected all three commands" >&2
  exit 2
fi
if [[ -z "${WITH_OFFLINE_TOOLS:-}" ]]; then
  if [[ "${OFFLINE_COUNT}" == "3" ]]; then
    WITH_OFFLINE_TOOLS=1
  else
    WITH_OFFLINE_TOOLS=0
  fi
fi
if [[ "${WITH_OFFLINE_TOOLS}" == "1" && "${OFFLINE_COUNT}" != "3" ]]; then
  echo "offline build requested but offline commands are missing" >&2
  exit 2
fi

DIST="${ROOT}/dist/${DIST_KIND}/${VERSION}"
PACKAGE_NAME="rf4_server_simulator-${VERSION}-windows-amd64"
STAGE="${DIST}/${PACKAGE_NAME}"
ASSET_NAME="RF4SS-Hub-${VERSION}-win-x64.zip"
if [[ "${RF4SS_CORE_ONLY:-0}" != 1 ]]; then ASSET_NAME="${PACKAGE_NAME}.zip"; fi
ASSET_PATH="${DIST}/${ASSET_NAME}"
RELEASE_NOTES="${DIST}/release-notes.md"

rm -rf "${DIST}"
mkdir -p "${STAGE}/bin"

echo "Building ${VERSION} from ${COMMIT_SHA}"
LDFLAGS="-s -w -X 'rf4server/internal/buildinfo.Version=${VERSION}' -X 'rf4server/internal/buildinfo.BuildTs=${BUILD_NUM_TS}' -X 'rf4server/internal/buildinfo.GitCommit=${SHORT_SHA}' -X 'rf4server/internal/buildinfo.SourceDir=${ROOT}'"
for command in gateway gameserver admin seed; do
  GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "${LDFLAGS}" \
    -o "${STAGE}/bin/${command}.exe" "./cmd/${command}"
done

if [[ "${WITH_OFFLINE_TOOLS:-0}" == "1" ]]; then
  for command in import-character local-membership; do
    GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "${LDFLAGS}" \
      -o "${STAGE}/bin/${command}.exe" "./cmd/${command}"
  done
  GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "${LDFLAGS} -H=windowsgui" \
    -o "${STAGE}/启动游戏.exe" ./cmd/local-launcher
fi

python3 tools/stage_preview.py "${STAGE}"

# 制品内自带的 version.json：结构与仓库根完全一致（schema/stable/preview），
# 只把本次构建写进当前通道，根文件里另一个通道原样带过去。
python3 - "${VERSION}" "${BUILD_NUM_TS}" "${ASSET_NAME}" "${ROOT}/version.json" "${STAGE}/version.json" "$CHANNEL" <<'PY'
import json, os, sys
from datetime import datetime, timezone

version, build_ts, asset_name, src, dst, channel = sys.argv[1:7]
base = "https://github.com/" + os.environ.get("GITHUB_REPOSITORY", "OpenFisherCommunity/rf4_server_simulator")
with open(src, encoding="utf-8") as f:
    data = json.load(f)
if data.get("schema") != 1:
    raise SystemExit(f"unexpected schema in {src}: {data.get('schema')!r}")
# 字段集合与顺序不能变：客户端按仓库根那份结构解析。
data[channel] = {
    "version": version,
    "build_ts": build_ts,
    "released_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "notes_url": f"{base}/releases/tag/{version}",
    # preview 用户给列表页（含 Pre-release），releases/latest 只指向正式版。
    "download_url": f"{base}/releases" if channel == "preview" else f"{base}/releases/latest",
    "download_mirror_url": (
        "https://gh-proxy.com/" + base + f"/releases/download/{version}/{asset_name}"
    ),
}
with open(dst, "w", encoding="utf-8") as f:
    json.dump(data, f, ensure_ascii=False, indent=2)
    f.write("\n")
PY

bash .github/scripts/stage-windows-quickstart.sh "${STAGE}" "${VERSION}" "${COMMIT_SHA}" "$CHANNEL"

cat > "${RELEASE_NOTES}" <<EOF
# rf4_server_simulator ${VERSION}

支持客户端版本：4.0.25034

${BRANCH_NOTE}- Commit：${COMMIT_SHA}
- 短 Commit ID：${SHORT_SHA}
- 构建时间（UTC）：${BUILD_TS}
- 构建方式：GitHub Actions

$(python3 tools/distribution_notes.py "$VERSION" 4.0.25034 "$COMMIT_SHA" "$CHANNEL")

## 问题反馈

- 交流群：379233540、225460820、1128152596、1134665746、1135201674（1/2/3 群已满）
- GitHub Issues：https://github.com/${GITHUB_REPOSITORY:-OpenFisherCommunity/rf4_server_simulator}/issues

## 最近提交

$(git log --invert-grep --grep='^chore(release):' -20 --format='- @%h %s')
EOF
cp "${RELEASE_NOTES}" "${STAGE}/发布说明.md"

CORE_PATH="$(python3 tools/package_core.py "$STAGE" "$VERSION" "$COMMIT_SHA" "$CHANNEL")"
echo "CORE=$CORE_PATH"
(cd "$DIST" && sha256sum "$(basename "$CORE_PATH")" > "$(basename "$CORE_PATH").sha256")
if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
  {
    echo "version=$VERSION"
    echo "build_ts=$BUILD_NUM_TS"
    echo "asset_path=$ASSET_PATH"
    echo "asset_name=$ASSET_NAME"
    echo "stage=$STAGE"
    echo "core_path=$CORE_PATH"
    echo "release_notes=$RELEASE_NOTES"
  } >> "$GITHUB_OUTPUT"
fi
if [[ "${RF4SS_CORE_ONLY:-0}" != 1 ]]; then
  RF4HUB_PACKAGE="$RF4HUB_PACKAGE" bash .github/scripts/finish-standalone.sh "$STAGE"
fi
