import hashlib
import json
import os
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest import mock

from stage_ofcl_package import stage


def make_package(path, root="OFCL-preview", separator="/"):
    prefix = f"{root}{separator}" if root else ""
    with zipfile.ZipFile(path, "w") as archive:
        for name, body in {
            "launcher.exe": b"launcher",
            "join.exe": b"join",
            "join-config-key.exe": b"join-key",
        }.items():
            archive.writestr(f"{prefix}bin{separator}{name}", body)
        archive.writestr(f"{prefix}README.md", b"# OFCL\n")
        archive.writestr(f"{prefix}LICENSE", b"MIT\n")
        archive.writestr(f"{prefix}快速开始.txt", b"start\n")
        archive.writestr(f"{prefix}发布说明.md", b"notes\n")
        archive.writestr(f"{prefix}docs{separator}join-exe.md", b"# Join\n")


class StageOFCLPackageTest(unittest.TestCase):
    def test_stages_client_and_trust_material(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            package = root / "OFCL-preview-windows-amd64.zip"
            target = root / "server"
            make_package(package)

            env = {
                "OFCL_RELEASE_TAG": "preview-test",
                "OFCL_ASSET_NAME": package.name,
            }
            with mock.patch.dict(os.environ, env, clear=False):
                stage(package, target)

            for name in ("launcher.exe", "join.exe", "join-config-key.exe"):
                self.assertTrue((target / "bin" / name).is_file())
            self.assertTrue((target / "bin" / "join.json").is_file())
            self.assertTrue((target / "certs" / "join-config.key").is_file())
            self.assertTrue((target / "加入服务器.cmd").is_file())
            self.assertTrue((target / "docs" / "OFCL-join-exe.md").is_file())

            join = json.loads((target / "bin" / "join.json").read_text(encoding="utf-8"))
            self.assertEqual(join["config_url"], "https://127.0.0.1:443/.well-known/rf4-join.json")
            self.assertEqual(len(join["config_key"]), 44)

            manifest = json.loads((target / "ofcl-package.json").read_text(encoding="utf-8"))
            self.assertEqual(manifest["source_release_tag"], "preview-test")
            self.assertEqual(
                manifest["source_asset_sha256"],
                hashlib.sha256(package.read_bytes()).hexdigest(),
            )
            self.assertEqual(
                (target / "加入服务器.cmd").read_bytes(),
                b'@echo off\r\ncd /d "%~dp0"\r\nstart "" "bin\\join.exe"\r\n',
            )

    def test_reuses_existing_config_key(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            package = root / "OFCL-preview-windows-amd64.zip"
            target = root / "server"
            make_package(package)

            stage(package, target)
            key_before = (target / "certs" / "join-config.key").read_bytes()
            join_before = (target / "bin" / "join.json").read_bytes()
            stage(package, target)

            self.assertEqual((target / "certs" / "join-config.key").read_bytes(), key_before)
            self.assertEqual((target / "bin" / "join.json").read_bytes(), join_before)

    def test_accepts_compress_archive_backslash_paths(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            package = root / "OFCL-preview-windows-amd64.zip"
            target = root / "server"
            make_package(package, root="", separator="\\")

            stage(package, target)

            self.assertTrue((target / "bin" / "launcher.exe").is_file())
            self.assertTrue((target / "docs" / "OFCL-join-exe.md").is_file())

    def test_rejects_package_without_client_entrypoint(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            package = root / "broken.zip"
            with zipfile.ZipFile(package, "w") as archive:
                archive.writestr("OFCL-preview/bin/join.exe", b"join")

            with self.assertRaisesRegex(ValueError, "launcher.exe"):
                stage(package, root / "server")


if __name__ == "__main__":
    unittest.main()
