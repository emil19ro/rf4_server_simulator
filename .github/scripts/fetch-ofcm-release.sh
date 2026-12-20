#!/usr/bin/env bash
set -euo pipefail
CHANNEL="${1:-}"
OUT_DIR="${2:-}"
if [[ "${CHANNEL}" != "stable" && "${CHANNEL}" != "preview" || -z "${OUT_DIR}" ]]; then echo "usage: $0 <stable|preview> <output-dir>" >&2; exit 2; fi
REPO="${OFCM_REPOSITORY:-OpenFisherCommunity/OFCM}"
API="https://api.github.com/repos/${REPO}"
AUTH=()
if [[ -n "${OFCM_COMPATIBILITY_TOKEN:-${GH_TOKEN:-}}" ]]; then AUTH=(-H "Authorization: Bearer ${OFCM_COMPATIBILITY_TOKEN:-${GH_TOKEN}}"); fi
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
mkdir -p "${OUT_DIR}"
if [[ "${CHANNEL}" == stable ]]; then curl -fsSL --retry 3 "${AUTH[@]}" "${API}/releases/latest" > "${TMP}/releases.json"; else curl -fsSL --retry 3 "${AUTH[@]}" "${API}/releases?per_page=100" > "${TMP}/releases.json"; fi
python3 - "${TMP}/releases.json" "${CHANNEL}" "${TMP}/selected.json" <<'PY'
import json, re, sys
rows = json.load(open(sys.argv[1], encoding='utf-8'))
channel = sys.argv[2]
if isinstance(rows, dict): rows = [rows]
def valid(row):
    tag = str(row.get('tag_name') or '')
    if row.get('draft') or bool(row.get('prerelease')) != (channel == 'preview'): return False
    if channel == 'stable' and not re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+', tag): return False
    if channel == 'preview' and not re.fullmatch(r'preview-[0-9a-f]{12}', tag): return False
    names = {str(a.get('name') or '') for a in row.get('assets', []) if a.get('state') == 'uploaded'}
    return {'OFCM-Client-win-x64.zip', 'OFCM-Server-win-x64.zip', 'OFCM-ServerOverlay.zip', 'ofcm-compatibility.json'} <= names and any(n.startswith('ofcm-interop-win-x64-') and n.endswith('.zip') for n in names)
rows = [r for r in rows if valid(r)]
rows.sort(key=lambda r: (str(r.get('published_at') or r.get('created_at') or ''), int(r.get('id') or 0)), reverse=True)
if not rows: raise SystemExit('no OFCM release with the required four assets')
row = rows[0]
assets = {a['name']: a for a in row['assets'] if a.get('state') == 'uploaded'}
interop = sorted(n for n in assets if n.startswith('ofcm-interop-win-x64-') and n.endswith('.zip'))
if len(interop) != 1: raise SystemExit('expected exactly one OFCM interop asset')
names = ['OFCM-Client-win-x64.zip', 'OFCM-Server-win-x64.zip', 'OFCM-ServerOverlay.zip', 'ofcm-compatibility.json', interop[0]]
selected = {'channel': channel, 'release_tag': row['tag_name'], 'published_at': row.get('published_at'), 'assets': {n: {'name': n, 'url': assets[n]['url'], 'browser_download_url': assets[n].get('browser_download_url'), 'size': assets[n].get('size'), 'digest': assets[n].get('digest')} for n in names}}
json.dump(selected, open(sys.argv[3], 'w', encoding='utf-8'), ensure_ascii=False, indent=2)
PY
python3 - "${TMP}/selected.json" "${OUT_DIR}" <<'PY'
import hashlib, json, os, pathlib, sys, urllib.request
selected = json.load(open(sys.argv[1], encoding='utf-8'))
out = pathlib.Path(sys.argv[2])
token = os.environ.get('OFCM_COMPATIBILITY_TOKEN') or os.environ.get('GH_TOKEN')
for asset in selected['assets'].values():
    headers = {'Accept': 'application/octet-stream', 'User-Agent': 'rf4ss-release'}
    if token: headers['Authorization'] = 'Bearer ' + token
    request = urllib.request.Request(asset['url'], headers=headers)
    with urllib.request.urlopen(request, timeout=180) as response: data = response.read()
    digest = 'sha256:' + hashlib.sha256(data).hexdigest()
    if len(data) != asset['size'] or digest != asset['digest']: raise SystemExit('asset digest mismatch: ' + asset['name'])
    (out / asset['name']).write_bytes(data)
(out / 'ofcm-release.json').write_text(json.dumps(selected, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
PY
echo "OFCM ${CHANNEL}: $(python3 -c "import json;print(json.load(open('${TMP}/selected.json'))['release_tag'])")"
if [[ -n "${GITHUB_OUTPUT:-}" ]]; then echo "release_dir=${OUT_DIR}" >> "${GITHUB_OUTPUT}"; echo "release_tag=$(python3 -c "import json;print(json.load(open('${TMP}/selected.json'))['release_tag'])")" >> "${GITHUB_OUTPUT}"; fi
