"""tools/start-server.ps1 的 Read-ConfigValues 配置解析回归。

用 PowerShell 自带的 Parser 从 start-server.ps1 里取出 Read-ConfigValues
的函数文本，载入后对临时 YAML 调用，把结果表转成 JSON 交给这里断言。
找不到 pwsh 时用例必须失败而不是跳过。
"""
import base64
import json
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
START_SERVER = HERE / "start-server.ps1"

# 在 pwsh 里：解析脚本 → 取函数文本 → 载入 → 调用 → 输出 JSON。
# 路径通过环境变量传入，避免路径中的单引号被当成脚本语法。
PS_HARNESS = r"""
$tokens = $null; $errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($env:RF4_START_SERVER, [ref]$tokens, [ref]$errors)
if (-not $ast) { throw 'ParseFile returned no AST' }
$fn = $ast.Find({
    param($n)
    $n -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq 'Read-ConfigValues'
}, $true)
if (-not $fn) { throw 'FunctionDefinitionAst Read-ConfigValues not found' }
if ($errors.Count) { throw 'ParseFile reported errors' }
Invoke-Expression $fn.Extent.Text
$vals = Read-ConfigValues $env:RF4_TEST_CONFIG
$vals | ConvertTo-Json -Compress
"""

# Windows PowerShell 5.1 会把无 BOM 的 UTF-8 中文脚本按系统 ANSI 代码页解码，
# 导致整份 start-server.ps1 解析失败。这里解析磁盘原文件，专门守住 5.1 兼容性。
PS51_PARSE_HARNESS = r"""
$tokens = $null
$errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($env:RF4_START_SERVER, [ref]$tokens, [ref]$errors)
$fn = $null
if ($ast) {
    $fn = $ast.Find({
        param($n)
        $n -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq 'Read-ConfigValues'
    }, $true)
}
$parseErrorCount = if ($null -eq $errors) { 0 } else { $errors.Count }
$messages = @($errors | ForEach-Object { $_.Message })
$result = [pscustomobject]@{
    PowerShellVersion = $PSVersionTable.PSVersion.ToString()
    ParseErrors = $parseErrorCount
    ErrorMessages = $messages
    HasAst = [bool]$ast
    HasReadConfigValues = [bool]$fn
}
$json = $result | ConvertTo-Json -Compress
[System.IO.File]::WriteAllText($env:RF4_PARSE_RESULT, $json, (New-Object System.Text.UTF8Encoding($false)))
"""


def run_read_config(yaml_text: str) -> dict:
    """跑真实的 Read-ConfigValues，返回解析结果（空表时返回 {}）。"""
    if not shutil.which("pwsh"):
        raise AssertionError("pwsh not found on PATH: start-server.ps1 cannot be exercised")
    with tempfile.TemporaryDirectory() as td:
        yml = Path(td) / "config.yaml"
        yml.write_text(yaml_text, encoding="utf-8")
        proc = subprocess.run(
            ["pwsh", "-NoProfile", "-Command", PS_HARNESS],
            env=dict(os.environ, RF4_START_SERVER=str(START_SERVER), RF4_TEST_CONFIG=str(yml)),
            capture_output=True,
            text=True,
            encoding="utf-8",
            timeout=60,
        )
        if proc.returncode != 0:
            raise AssertionError(
                "pwsh failed rc=%s\nstdout=%s\nstderr=%s" % (proc.returncode, proc.stdout, proc.stderr)
            )
        out = proc.stdout.strip()
        if not out:
            return {}
        return json.loads(out)


def run_ps51_parse(script_path: Path) -> dict:
    """用 Windows PowerShell 5.1 解析原脚本；找不到 powershell.exe 必须明确失败。"""
    system_root = os.environ.get("SystemRoot") or os.environ.get("WINDIR") or r"C:\Windows"
    ps51 = Path(system_root) / "System32" / "WindowsPowerShell" / "v1.0" / "powershell.exe"
    if not ps51.is_file():
        raise AssertionError(
            "Windows PowerShell 5.1 not found at %s: cannot verify start-server.ps1 parse compatibility"
            % ps51
        )
    encoded = base64.b64encode(PS51_PARSE_HARNESS.encode("utf-16-le")).decode("ascii")
    with tempfile.TemporaryDirectory() as td:
        result_file = Path(td) / "parse-result.json"
        env = os.environ.copy()
        env["RF4_START_SERVER"] = str(script_path)
        env["RF4_PARSE_RESULT"] = str(result_file)
        proc = subprocess.run(
            [str(ps51), "-NoProfile", "-NonInteractive", "-EncodedCommand", encoded],
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=60,
            env=env,
        )
        if proc.returncode != 0:
            raise AssertionError(
                "Windows PowerShell 5.1 failed rc=%s\nstdout=%s\nstderr=%s"
                % (proc.returncode, proc.stdout, proc.stderr)
            )
        if not result_file.is_file():
            raise AssertionError(
                "Windows PowerShell 5.1 produced no parse result\nstdout=%s\nstderr=%s"
                % (proc.stdout, proc.stderr)
            )
        return json.loads(result_file.read_text(encoding="utf-8"))


class ReadConfigValuesTest(unittest.TestCase):
    def test_three_level_keys_resolve(self):
        cfg = run_read_config(
            "gateway:\n"
            '  obs_addr: ":9501"\n'
            "  tunnel:\n"
            '    addr: "127.0.0.1:9401"\n'
            '    psk: "replace-with-shared-random-secret"\n'
            "game:\n"
            "  tunnel:\n"
            '    addr: "127.0.0.1:9401"\n'
            '  obs_addr: ":9502"\n'
        )
        self.assertEqual(cfg.get("game.tunnel.addr"), "127.0.0.1:9401")
        self.assertEqual(cfg.get("gateway.tunnel.addr"), "127.0.0.1:9401")
        self.assertEqual(cfg.get("gateway.tunnel.psk"), "replace-with-shared-random-secret")

    def test_two_level_keys_unchanged(self):
        cfg = run_read_config(
            'env: dev             # 运行环境标识：dev | prod\n'
            "gateway:\n"
            '  login_addr: ":443"                  # HTTPS 登录监听地址\n'
            '  obs_addr: ":9501"                   # 健康检查监听地址\n'
            '  server_name: "RF4_566"              # 登录应答中返回的服务器名称。\n'
            "  max_conns: 512                      # realtime 最大并发连接数\n"
            "game:\n"
            '  obs_addr: ":9502"\n'
            "admin:\n"
            '  http_addr: "127.0.0.1:8080"                 # 独立管理后台的监听地址\n'
            '  jwt_secret: "replace-with-long-random-secret"  # 管理员会话 token 的签名密钥。\n'
        )
        self.assertEqual(cfg.get("game.obs_addr"), ":9502")
        self.assertEqual(cfg.get("gateway.obs_addr"), ":9501")
        self.assertEqual(cfg.get("gateway.login_addr"), ":443")
        self.assertEqual(cfg.get("gateway.server_name"), "RF4_566")
        self.assertEqual(cfg.get("gateway.max_conns"), "512")
        self.assertEqual(cfg.get("admin.http_addr"), "127.0.0.1:8080")
        self.assertEqual(cfg.get("admin.jwt_secret"), "replace-with-long-random-secret")
        # 顶层 `key: value` 也应取到值。
        self.assertEqual(cfg.get("env"), "dev")

    def test_deeper_levels_follow_indent_stack(self):
        cfg = run_read_config(
            "game:\n"
            "  weather:\n"
            "    randomize: true                   # false=沿用地图模板的固定 kind 顺序。\n"
            "    cycle_days: 64                    # 每图序列天数，最小 8。\n"
            "  tunnel:\n"
            "    addr: '127.0.0.1:9401'            # 内部隧道监听地址。\n"
            "    auth:\n"
            '      token: "abc"\n'
            "      retry: 3\n"
        )
        self.assertEqual(cfg.get("game.weather.randomize"), "true")
        self.assertEqual(cfg.get("game.weather.cycle_days"), "64")
        self.assertEqual(cfg.get("game.tunnel.addr"), "127.0.0.1:9401")
        self.assertEqual(cfg.get("game.tunnel.auth.token"), "abc")
        self.assertEqual(cfg.get("game.tunnel.auth.retry"), "3")

    def test_list_item_and_misplaced_keys(self):
        # 列表项 "- addr: x" 不应被当成缩进键挂到顶层 section。
        cfg = run_read_config(
            "game:\n"
            "  tunnel:\n"
            '    addr: "127.0.0.1:9401"\n'
            "  upstreams:\n"
            '    - addr: "10.0.0.1:80"\n'
            '    - addr: "10.0.0.2:80"\n'
            "  obs_addr: \":9502\"\n"
        )
        self.assertEqual(cfg.get("game.tunnel.addr"), "127.0.0.1:9401")
        self.assertEqual(cfg.get("game.obs_addr"), ":9502")
        # 缩进键不再被错挂到顶层 section 上。
        self.assertNotIn("game.addr", cfg)
        self.assertNotIn("game.upstreams.addr", cfg)

    def test_section_head_with_trailing_comment(self):
        # 段头带尾注释 / 顶层段之间夹注释行，都不能打乱层级栈。
        cfg = run_read_config(
            "# 顶层注释\n"
            "\n"
            "gateway:\n"
            "  tunnel:  # 内部隧道\n"
            '    addr: "127.0.0.1:9401"   # 地址\n'
            "  # 段内注释\n"
            '  obs_addr: ":9501"\n'
            "game:\n"
            "  tunnel:\n"
            '    addr: "127.0.0.1:9402"\n'
            '  obs_addr: ":9502"\n'
        )
        self.assertEqual(cfg.get("gateway.tunnel.addr"), "127.0.0.1:9401")
        self.assertEqual(cfg.get("gateway.obs_addr"), ":9501")
        self.assertEqual(cfg.get("game.tunnel.addr"), "127.0.0.1:9402")
        self.assertEqual(cfg.get("game.obs_addr"), ":9502")
        for bad in ("gateway.addr", "game.addr", "gateway.tunnel.tunnel"):
            self.assertNotIn(bad, cfg)

    def test_top_level_key_value(self):
        cfg = run_read_config(
            "env: dev             # 运行环境标识\n"
            "listen: ':443'\n"
            "gateway:\n"
            '  obs_addr: ":9501"\n'
        )
        self.assertEqual(cfg.get("gateway.obs_addr"), ":9501")
        self.assertEqual(cfg.get("env"), "dev")
        self.assertEqual(cfg.get("listen"), ":443")


class StartServerScriptCompatibilityTest(unittest.TestCase):
    def test_script_starts_with_utf8_bom(self):
        raw = START_SERVER.read_bytes()
        self.assertTrue(
            raw.startswith(b"\xef\xbb\xbf"),
            "tools/start-server.ps1 must start with UTF-8 BOM (EF BB BF); got %s"
            % " ".join("%02X" % b for b in raw[:3]),
        )

    @unittest.skipUnless(os.name == "nt", "Windows PowerShell 5.1 requires Windows")
    def test_windows_powershell_51_parses_original_script(self):
        result = run_ps51_parse(START_SERVER)
        self.assertTrue(
            result["PowerShellVersion"].startswith("5.1."),
            "expected Windows PowerShell 5.1, got %s" % result["PowerShellVersion"],
        )
        self.assertTrue(result["HasAst"], "ParseFile returned no AST")
        messages = result.get("ErrorMessages") or []
        if isinstance(messages, str):
            messages = [messages]
        self.assertEqual(
            result["ParseErrors"],
            0,
            "Windows PowerShell 5.1 ParseFile reported errors: %s" % "; ".join(messages),
        )
        self.assertTrue(
            result["HasReadConfigValues"],
            "FunctionDefinitionAst Read-ConfigValues not found by Windows PowerShell 5.1",
        )


if __name__ == "__main__":
    unittest.main()
