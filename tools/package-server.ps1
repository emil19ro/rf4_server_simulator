# 一键打包服务端：编译 gateway.exe / gameserver.exe / admin.exe 三个服务端程序。
#
# 与 build.ps1 的区别：
#   build.ps1 面向 launcher 架构（含 launcher.exe，并主动删除 admin.exe）；
#   本脚本面向「命令行直跑三个进程」的部署方式，产出 gateway + gameserver + admin，
#   并把版本号/构建时间/提交号编进二进制（沿用 build.ps1 的 ldflags 约定）。
#
# 用法：
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools/package-server.ps1
#   可选参数：
#     -OutDir     输出目录（默认 dist\server-<版本>）
#     -Zip        额外打成一个 zip
#     -Clean      先清空输出目录
#     -NoVendor   不复制 server_data（静态库约 19MB，不需要时跳过）
param(
    [string]$OutDir = '',
    [switch]$Zip,
    [switch]$Clean,
    [switch]$NoVendor
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root

function Write-Step([string]$text) {
    Write-Host ''
    Write-Host "== $text ==" -ForegroundColor Cyan
}
function Write-OK([string]$text) { Write-Host "   $text" -ForegroundColor Green }
function Write-Warn([string]$text) { Write-Host "   $text" -ForegroundColor Yellow }
function Fail([string]$text) {
    Write-Host ''
    Write-Host "[失败] $text" -ForegroundColor Red
    exit 1
}

# ---- 构建标识（与 build.ps1 / Makefile 保持同一套 ldflags）----
$version  = Get-Date -Format 'yyyyMMddHHmmss'
$buildTs  = (Get-Date).ToUniversalTime().ToString('yyyyMMddHHmmss')
$sourceDir = $root -replace '\\', '/'
$commit = 'unknown'
try {
    $sha = (& git rev-parse --short HEAD 2>$null | Select-Object -First 1)
    if ($LASTEXITCODE -eq 0 -and $sha) { $commit = ([string]$sha).Trim() }
} catch { }

$ldflags = "-s -w -X 'rf4server/internal/buildinfo.Version=$version'" +
           " -X 'rf4server/internal/buildinfo.BuildTs=$buildTs'" +
           " -X 'rf4server/internal/buildinfo.GitCommit=$commit'" +
           " -X 'rf4server/internal/buildinfo.SourceDir=$sourceDir'"

if (-not $OutDir) { $OutDir = Join-Path $root "dist\server-$version" }
if (-not [IO.Path]::IsPathRooted($OutDir)) { $OutDir = Join-Path $root $OutDir }

Write-Step '打包信息'
Write-OK "版本      $version"
Write-OK "构建时间  $buildTs (UTC)"
Write-OK "提交      $commit"
Write-OK "输出目录  $OutDir"

if (-not (Get-Command go -ErrorAction SilentlyContinue)) { Fail '找不到 go 命令。' }
Write-OK "Go        $((& go version))"

if ($Clean -and (Test-Path -LiteralPath $OutDir)) {
    Write-Step '清理输出目录'
    Remove-Item -LiteralPath $OutDir -Recurse -Force
    Write-OK '已清空'
}
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

# ---- 编译三个服务端程序 ----
Write-Step '编译'
# 顺序有意义：gateway 与 gameserver 是常驻服务，admin 是管理后台。
# 三者都编进同一份 ldflags，保证面板/日志里显示的身份一致。
$targets = @('gateway', 'gameserver', 'admin')
$built = @{}
foreach ($name in $targets) {
    $out = Join-Path $OutDir "$name.exe"
    & go build -trimpath -ldflags $ldflags -o $out "./cmd/$name"
    if ($LASTEXITCODE -ne 0) { Fail "编译 $name 失败（exit $LASTEXITCODE）" }
    $hash = (Get-FileHash -LiteralPath $out -Algorithm SHA256).Hash.ToLower()
    $size = (Get-Item -LiteralPath $out).Length
    $built[$name] = [pscustomobject]@{ Name = "$name.exe"; Hash = $hash; Size = $size }
    Write-OK ("{0,-16} {1,12:N0} 字节  sha256 {2}..." -f "$name.exe", $size, $hash.Substring(0, 16))
}

# ---- 附带运行所需文件 ----
Write-Step '附带运行文件'

# seed 是初始化工具（首次建库、导入静态配置），部署包必须带上。
$seedOut = Join-Path $OutDir 'seed.exe'
& go build -trimpath -ldflags $ldflags -o $seedOut ./cmd/seed
if ($LASTEXITCODE -ne 0) { Fail "编译 seed 失败（exit $LASTEXITCODE）" }
$seedHash = (Get-FileHash -LiteralPath $seedOut -Algorithm SHA256).Hash.ToLower()
Write-OK ("{0,-16} {1,12:N0} 字节  sha256 {2}..." -f 'seed.exe', (Get-Item $seedOut).Length, $seedHash.Substring(0, 16))

# 配置模板：没有 config.yaml 时可直接改名使用。
$cfgExample = Join-Path $root 'config.example.yaml'
if (Test-Path -LiteralPath $cfgExample) {
    Copy-Item -LiteralPath $cfgExample -Destination (Join-Path $OutDir 'config.example.yaml') -Force
    Write-OK 'config.example.yaml'
} else {
    Write-Warn '未找到 config.example.yaml，跳过'
}

# 静态配置库：gateway/gameserver 都要 ATTACH 它，缺了起不来。
if (-not $NoVendor) {
    $staticDir = Join-Path $root 'server_data'
    if (Test-Path -LiteralPath $staticDir) {
        $staticOut = Join-Path $OutDir 'server_data'
        New-Item -ItemType Directory -Force -Path $staticOut | Out-Null
        Copy-Item -Path (Join-Path $staticDir '*') -Destination $staticOut -Recurse -Force
        $bytes = (Get-ChildItem $staticOut -Recurse -File | Measure-Object Length -Sum).Sum
        Write-OK ('server_data\        {0,12:N0} 字节' -f $bytes)
    } else {
        Write-Warn '未找到 server_data/，跳过（部署时会因静态库缺失起不来）'
    }
} else {
    Write-Warn '按 -NoVendor 跳过 server_data'
}

# 启动脚本：直接复用仓库里的那一份，避免两处逻辑漂移。
$starter = Join-Path $root 'tools\start-server.ps1'
if (Test-Path -LiteralPath $starter) {
    Copy-Item -LiteralPath $starter -Destination (Join-Path $OutDir 'start-server.ps1') -Force
    Write-OK 'start-server.ps1'
}
$starterCmd = Join-Path $root 'start-server.cmd'
if (Test-Path -LiteralPath $starterCmd) {
    Copy-Item -LiteralPath $starterCmd -Destination (Join-Path $OutDir 'start-server.cmd') -Force
    Write-OK 'start-server.cmd'
}

# ---- 构建清单 ----
Write-Step '写构建清单'
$manifest = [ordered]@{
    schema      = 1
    version     = $version
    build_ts    = $buildTs
    git_commit  = $commit
    source_dir  = $sourceDir
    built_at    = (Get-Date).ToString('o')
    binaries    = @(
        foreach ($name in $targets) {
            [ordered]@{ name = $built[$name].Name; bytes = $built[$name].Size; sha256 = $built[$name].Hash }
        }
        [ordered]@{ name = 'seed.exe'; bytes = (Get-Item $seedOut).Length; sha256 = $seedHash }
    )
}
$manifestPath = Join-Path $OutDir 'build-manifest.json'
$manifest | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $manifestPath -Encoding UTF8
Write-OK 'build-manifest.json'

# ---- 可选打包 ----
if ($Zip) {
    Write-Step '打包 zip'
    $zipPath = "$OutDir.zip"
    if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
    Compress-Archive -Path (Join-Path $OutDir '*') -DestinationPath $zipPath -CompressionLevel Optimal
    $zipHash = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLower()
    $zipSize = (Get-Item -LiteralPath $zipPath).Length
    Write-OK ("{0}  {1:N0} 字节  sha256 {2}" -f (Split-Path $zipPath -Leaf), $zipSize, $zipHash)
}

Write-Step '完成'
Write-Host ''
Write-Host "  产物目录  $OutDir" -ForegroundColor White
Write-Host "  服务端程序 gateway.exe / gameserver.exe / admin.exe / seed.exe" -ForegroundColor Gray
Write-Host ''
Write-Host '  部署到目标机器后：' -ForegroundColor Gray
Write-Host '    1) 复制 config.example.yaml 为 config.yaml，替换 psk / jwt_secret / password 等占位值' -ForegroundColor Gray
Write-Host '    2) 运行 seed.exe -config config.yaml 初始化数据库' -ForegroundColor Gray
Write-Host '    3) 运行 start-server.cmd（或 tools/start-server.ps1）' -ForegroundColor Gray
