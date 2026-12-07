#!/usr/bin/env python3
"""Embed an OFCL client package into an rf4ss release stage."""

from pathlib import Path, PurePosixPath
import base64
import hashlib
import json
import os
import shutil
import subprocess
import sys
import zipfile


OFCL_FILES = ("launcher.exe", "join.exe", "join-config-key.exe")
OPTIONAL_DOCS = {
    "README.md": "README-OFCL.md",
    "LICENSE": "LICENSE-OFCL",
    "快速开始.txt": "OFCL-快速开始.txt",
    "发布说明.md": "OFCL-发布说明.md",
}


def _member_for(zf, name):
    suffix = PurePosixPath("bin") / name
    matches = [
        member
        for member in zf.namelist()
        if not member.endswith(("/", "\\"))
        and PurePosixPath(member.replace("\\", "/")).parts[-2:] == suffix.parts
    ]
    if len(matches) != 1:
        raise ValueError(f"OFCL package must contain exactly one bin/{name}")
    return matches[0]


def _copy_member(zf, member, destination):
    destination.parent.mkdir(parents=True, exist_ok=True)
    with zf.open(member) as source, destination.open("wb") as target:
        shutil.copyfileobj(source, target)


def _derive_public_key(key_path):
    result = subprocess.run(
        ["openssl", "pkey", "-in", str(key_path), "-pubout", "-outform", "DER"],
        check=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if len(result.stdout) < 32:
        raise ValueError("OpenSSL returned an invalid Ed25519 public key")
    return base64.b64encode(result.stdout[-32:]).decode("ascii")


def _ensure_key(path):
    if path.is_file():
        return
    path.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(
        ["openssl", "genpkey", "-algorithm", "ED25519", "-out", str(path)],
        check=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    path.chmod(0o600)


def _sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def _write_json(path, value):
    with path.open("w", encoding="utf-8", newline="\n") as target:
        json.dump(value, target, ensure_ascii=False, indent=2)
        target.write("\n")


def stage(package, target):
    package = Path(package).resolve()
    target = Path(target).resolve()
    if not package.is_file():
        raise ValueError(f"OFCL package not found: {package}")

    with zipfile.ZipFile(package) as zf:
        bad = zf.testzip()
        if bad:
            raise ValueError(f"OFCL package contains a corrupt entry: {bad}")

        members = {name: _member_for(zf, name) for name in OFCL_FILES}
        launcher_parts = PurePosixPath(members["launcher.exe"].replace("\\", "/")).parts
        if len(launcher_parts) < 2:
            raise ValueError("OFCL launcher must be under bin/")
        root_parts = launcher_parts[:-2]
        package_root = PurePosixPath(*root_parts) if root_parts else PurePosixPath()
        package_members = {
            member.replace("\\", "/"): member
            for member in zf.namelist()
            if not member.endswith(("/", "\\"))
        }

        bin_dir = target / "bin"
        cert_dir = target / "certs"
        docs_dir = target / "docs"
        bin_dir.mkdir(parents=True, exist_ok=True)
        cert_dir.mkdir(parents=True, exist_ok=True)
        docs_dir.mkdir(parents=True, exist_ok=True)

        for name, member in members.items():
            _copy_member(zf, member, bin_dir / name)

        for source_name, target_name in OPTIONAL_DOCS.items():
            normalized = str(package_root / source_name)
            if normalized in package_members:
                member = package_members[normalized]
                _copy_member(zf, member, target / target_name)
        join_doc = str(package_root / "docs" / "join-exe.md")
        if join_doc in package_members:
            member = package_members[join_doc]
            _copy_member(zf, member, docs_dir / "OFCL-join-exe.md")

    key_path = cert_dir / "join-config.key"
    _ensure_key(key_path)
    public_key = _derive_public_key(key_path)
    _write_json(
        bin_dir / "join.json",
        {
            "config_url": "https://127.0.0.1:443/.well-known/rf4-join.json",
            "config_key": public_key,
            "cert": "server.crt",
            "region": "CN",
        },
    )

    (target / "加入服务器.cmd").write_bytes(
        b'@echo off\r\ncd /d "%~dp0"\r\nstart "" "bin\\join.exe"\r\n'
    )
    _write_json(
        target / "ofcl-package.json",
        {
            "schema": 1,
            "source_release_tag": os.environ.get("OFCL_RELEASE_TAG", ""),
            "source_asset_name": os.environ.get("OFCL_ASSET_NAME", package.name),
            "source_asset_sha256": os.environ.get("OFCL_SHA256", _sha256(package)),
            "entrypoints": [f"bin/{name}" for name in OFCL_FILES],
        },
    )


def main(argv):
    if len(argv) != 3:
        print("usage: stage_ofcl_package.py <OFCL-windows-amd64.zip> <server-stage>", file=sys.stderr)
        return 2
    try:
        stage(argv[1], argv[2])
    except (OSError, subprocess.CalledProcessError, ValueError, zipfile.BadZipFile) as exc:
        print(str(exc), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
