"""Build the two user-facing Hub distributions around one reviewed server ZIP."""
from __future__ import annotations
import hashlib, json, shutil, sys, tempfile, zipfile
from pathlib import Path

def sha(path: Path) -> str:
    h=hashlib.sha256()
    with path.open('rb') as f:
        for chunk in iter(lambda:f.read(1024*1024), b''): h.update(chunk)
    return h.hexdigest()

def safe_extract(source: Path, target: Path) -> None:
    with zipfile.ZipFile(source) as zf:
        names=set()
        for info in zf.infolist():
            name=info.filename.replace('\\','/')
            if name.endswith('/'):
                continue
            if not name.startswith('RF4-Hub/') or name in names or '..' in Path(name).parts:
                raise ValueError('unsafe or duplicate Hub entry: '+name)
            names.add(name)
            out=target/name
            out.parent.mkdir(parents=True, exist_ok=True)
            out.write_bytes(zf.read(info))
    if not (target/'RF4-Hub/RF4Hub.exe').is_file(): raise ValueError('Hub package is missing RF4Hub.exe')

def extract_interop(source: Path, target: Path) -> None:
    with zipfile.ZipFile(source) as zf:
        prefix='BepInEx/interop/'
        files=[i for i in zf.infolist() if i.filename.startswith(prefix) and i.filename.endswith('.dll')]
        if not files: raise ValueError('interop package has no BepInEx/interop DLLs')
        target.mkdir(parents=True, exist_ok=True)
        for info in files:
            name=Path(info.filename).name
            if name != info.filename[len(prefix):] or name in ('','.','..'): raise ValueError('unsafe interop entry')
            (target/name).write_bytes(zf.read(info))

def write_json(path: Path, value: object) -> None:
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2)+'\n', encoding='utf-8')

def build(flavor: str, tag: str, game: str, channel: str, hub: Path, server: Path, out: Path, ofcm_dir: Path|None=None) -> Path:
    if flavor not in ('hub','hub-mod'): raise ValueError(flavor)
    out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='rf4ss-integrated-') as temp_name:
        root=Path(temp_name); safe_extract(hub,root); app=root/'RF4-Hub'; components=app/'components'; components.mkdir(parents=True,exist_ok=True)
        shutil.copy2(server,components/server.name)
        manifest={'schema':1,'component':'rf4ss-distribution','channel':channel,'flavor':flavor,
                  'gameVersion':game,'serverTag':tag,'serverAsset':server.name,
                  'serverSha256':sha(server),'hubAsset':hub.name,'hubSha256':sha(hub)}
        if flavor=='hub-mod':
            if not ofcm_dir or not (ofcm_dir/'ofcm-release.json').is_file(): raise ValueError('OFCM release directory is required for hub-mod')
            release=json.loads((ofcm_dir/'ofcm-release.json').read_text(encoding='utf-8')); assets=release['assets']; client=assets['OFCM-Client-win-x64.zip']; interop=next(v for k,v in assets.items() if k.startswith('ofcm-interop-win-x64-'))
            with zipfile.ZipFile(ofcm_dir/client['name']) as zf: game_manifest=json.loads(zf.read('ofcm-package.json'))
            if game_manifest.get('gameVersion')!=game or game_manifest.get('apiVersion') not in ('0.8.0','0.9.0'): raise ValueError('OFCM client game or API version mismatch')
            shutil.copy2(ofcm_dir/client['name'],components/f"client-{game}-{game_manifest['apiVersion']}.zip")
            extract_interop(ofcm_dir/interop['name'],components/f'interop-{game}')
            ofcm_target=app/'components/ofcm'; ofcm_target.mkdir(parents=True,exist_ok=True)
            compatibility=assets['ofcm-compatibility.json']
            for name in ('OFCM-Server-win-x64.zip','OFCM-ServerOverlay.zip','ofcm-compatibility.json',interop['name']): shutil.copy2(ofcm_dir/name,ofcm_target/name)
            manifest['ofcm']={'releaseTag':release['release_tag'],'clientAsset':client['name'],'clientSha256':client['digest'],'interopAsset':interop['name'],'interopSha256':interop['digest'],'serverAsset':'OFCM-Server-win-x64.zip','overlayAsset':'OFCM-ServerOverlay.zip','compatibilityAsset':compatibility['name'],'compatibilitySha256':compatibility['digest']}
        write_json(app/'rf4ss-distribution.json',manifest)
        name=f"RF4SS-{'Hub-Mod' if flavor=='hub-mod' else 'Hub'}-{tag}-win-x64.zip"; target=out/name
        with zipfile.ZipFile(target,'w',zipfile.ZIP_DEFLATED,compresslevel=6) as zf:
            for file in sorted(app.rglob('*')):
                if file.is_file(): zf.write(file,'RF4-Hub/'+file.relative_to(app).as_posix())
        (out/(name+'.sha256')).write_text(f'{sha(target)}  {name}\n',encoding='ascii')
        return target

if __name__=='__main__':
    if len(sys.argv) not in (8,9): raise SystemExit('usage: package_integrated.py <hub|hub-mod> <tag> <game> <channel> <hub.zip> <server.zip> <out> [ofcm-dir]')
    result=build(sys.argv[1],sys.argv[2],sys.argv[3],sys.argv[4],Path(sys.argv[5]),Path(sys.argv[6]),Path(sys.argv[7]),Path(sys.argv[8]) if len(sys.argv)==9 else None); print(result)
