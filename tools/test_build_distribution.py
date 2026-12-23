"""Exercise the two shipping entry points without uploading or building Go binaries."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

from check_release_notes import valid_notes
from package_core import FILES

ROOT = Path(__file__).resolve().parents[1]
SHA = "a" * 40


class DistributionTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        scripts = self.root / ".github/scripts"
        scripts.mkdir(parents=True)
        for src in (ROOT / ".github/scripts").glob("build-*.sh"):
            shutil.copyfile(src, scripts / src.name)
        shutil.copyfile(ROOT / ".github/scripts/stage-windows-quickstart.sh", scripts / "stage-windows-quickstart.sh")
        (scripts / "finish-standalone.sh").write_text('printf "%s" "$RF4HUB_PACKAGE" > standalone\n')
        for name in FILES:
            if not name.startswith("bin/"):
                path = self.root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text("fixture")
        for name in ("internal/buildinfo/host.json", "tools/package_core.py",
                     "tools/stage_preview.py", "tools/distribution_notes.py"):
            dst = self.root / name
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(ROOT / name, dst)
        self.original = {"schema": 1, "stable": {"version": "old"}, "preview": {"version": "old"}}
        (self.root / "version.json").write_text(json.dumps(self.original))
        subprocess.run(["git", "init", "-q"], cwd=self.root, check=True)
        subprocess.run(["git", "add", "."], cwd=self.root, check=True, capture_output=True)

    def invoke(self, entry, args, *, core=True, status=0):
        env = dict(os.environ, PYTHON=Path(sys.executable).as_posix(), PYTHONUTF8="1",
                   RF4SS_CORE_ONLY="1" if core else "0", RF4HUB_PACKAGE="", WITH_OFFLINE_TOOLS="",
                   GITHUB_OUTPUT="outputs", GITHUB_REPOSITORY="example/project")
        # Use the real version writer, staging, packaging and SHA tools.
        harness = r'''
python3() { "$PYTHON" "$@"; }
go() {
    printf '%s\n' "$*" >> builds
    while [[ "$#" -gt 0 && "$1" != -o ]]; do shift; done
    [[ "$#" -ge 2 ]] || return 1
    printf fixture > "$2"
}
source "$@"
'''
        bash = shutil.which("bash")
        if os.name == "nt":
            git_bash = Path(os.environ.get("ProgramFiles", "C:/Program Files")) / "Git/bin/bash.exe"
            if git_bash.is_file():
                bash = str(git_bash)
        proc = subprocess.run([bash or "bash", "-c", harness, "test", ".github/scripts/build-" + entry + ".sh", *args],
                              cwd=self.root, env=env, capture_output=True, timeout=60)
        self.assertEqual(proc.returncode, status, (proc.stdout + proc.stderr).decode("utf-8", errors="replace"))

    def test_preview_and_release(self):
        for entry, channel, args in (("preview", "preview", [SHA]), ("release", "stable", ["v1.2.3", SHA])):
            with self.subTest(channel=channel):
                self.invoke(entry, args)
                output = dict(line.split("=", 1) for line in (self.root / "outputs").read_text().splitlines())
                version = output["version"]
                if entry == "preview":
                    self.assertRegex(version, r"^preview-\d{8}T\d{6}Z-aaaaaaa$")
                else:
                    self.assertEqual(version, "v1.2.3")
                dist = self.root / "dist" / entry / version
                archive, = dist.glob("RF4SS-Core-*.zip")
                self.assertTrue(output["core_path"].endswith(archive.name))
                self.assertEqual(output["asset_name"], f"RF4SS-Hub-{version}-win-x64.zip")
                checksum = Path(str(archive) + ".sha256").read_text().split()[0]
                self.assertEqual(checksum, hashlib.sha256(archive.read_bytes()).hexdigest())
                with zipfile.ZipFile(archive) as z:
                    data = json.loads(z.read("version.json"))
                    self.assertEqual(json.loads(z.read("rf4ss-build.json"))["channel"], channel)
                other = "stable" if entry == "preview" else "preview"
                self.assertEqual(data[other], self.original[other])
                self.assertEqual(data[channel]["build_ts"], output["build_ts"])
                suffix = "/releases" if entry == "preview" else "/releases/latest"
                self.assertEqual(data[channel]["download_url"], "https://github.com/example/project" + suffix)
                notes = (dist / "release-notes.md").read_text(encoding="utf-8")
                self.assertTrue(valid_notes(notes), channel)
                self.assertEqual("分支：main" in notes, entry == "preview")
                self.assertIn("预览版" if entry == "preview" else "正式版", notes)
                self.assertFalse((self.root / "standalone").exists())
                builds = (self.root / "builds").read_text(encoding="utf-8").splitlines()
                self.assertEqual(len(builds), 4)
                for line in builds:
                    for field in ("Version", "BuildTs", "GitCommit", "SourceDir"):
                        self.assertIn("internal/buildinfo." + field + "=", line)
                (self.root / "builds").unlink()
                (self.root / "outputs").unlink()

    def test_standalone_argument(self):
        (self.root / "hub.zip").write_bytes(b"fixture")
        self.invoke("release", ["v1.2.3", SHA, "hub.zip"], core=False)
        self.assertEqual((self.root / "standalone").read_text(), "hub.zip")
        self.assertIn("asset_name=rf4_server_simulator-v1.2.3-windows-amd64.zip",
                      (self.root / "outputs").read_text())

    def test_guardrails(self):
        self.invoke("release", ["bad", SHA], status=2)
        self.invoke("preview", ["bad"], status=2)
        self.invoke("release", ["v1.2.3", SHA], core=False, status=2)
        command = self.root / "cmd/import-character/main.go"
        command.parent.mkdir(parents=True)
        command.touch()
        self.invoke("preview", [SHA], status=2)
        self.assertFalse((self.root / "builds").exists())
