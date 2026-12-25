# clientlog.ps1 - extract RF4 client (Unity) exceptions from Player.log
#
# Usage:
#   .\tools\clientlog.ps1                 # last 10 exception blocks
#   .\tools\clientlog.ps1 -Last 30 -Frames 6
#   .\tools\clientlog.ps1 -Since '12:01'  # only blocks from that local time: 'HH:mm'/'HH:mm:ss' = today (yesterday if later than now), 'yyyy.MM.dd HH:mm:ss' = exact
#
# Player.log lives under LocalLow and is often flushed late; pass -Prev to read
# Player-prev.log instead.
param(
    [int]$Last = 10,
    [int]$Frames = 6,
    [string]$Since = '',
    [switch]$Prev,
    [string]$Path = ''
)

$ErrorActionPreference = 'Stop'
if (-not $Path) {
    $dir = Join-Path $env:USERPROFILE 'AppData\LocalLow\Russian Fishing LLC\Russian Fishing 4'
    $name = if ($Prev) { 'Player-prev.log' } else { 'Player.log' }
    $Path = Join-Path $dir $name
}
if (-not (Test-Path -LiteralPath $Path)) {
    Write-Host ('no log: ' + $Path) -ForegroundColor Red
    Write-Host 'start the game, reproduce the bug, then quit the game (the log is written on exit).'
    return
}

$timeFmt = 'yyyy.MM.dd HH:mm:ss'
$inv = [System.Globalization.CultureInfo]::InvariantCulture
$sinceTime = $null
if ($Since) {
    if ($Since -match '^(?:[01]\d|2[0-3]):[0-5]\d(?::[0-5]\d)?$') {
        $now = Get-Date
        $h, $m, $s = $Since -split ':'
        $sinceTime = $now.Date.AddHours([int]$h).AddMinutes([int]$m)
        if ($s) { $sinceTime = $sinceTime.AddSeconds([int]$s) }
        if ($sinceTime -gt $now) { $sinceTime = $sinceTime.AddDays(-1) }
    }
    elseif ($Since -match '^\d{4}\.\d{2}\.\d{2} \d{2}:\d{2}:\d{2}$') {
        $sinceTime = [datetime]::ParseExact($Since, $timeFmt, $inv)
    }
    else {
        throw ("-Since '" + $Since + "' is not a time: use 'HH:mm', 'HH:mm:ss' or 'yyyy.MM.dd HH:mm:ss'")
    }
}

$lines = @(Get-Content -LiteralPath $Path -Encoding UTF8)
$blocks = @()
for ($i = 0; $i -lt $lines.Count; $i++) {
    $ln = $lines[$i]
    if ($ln -match '^\d{4}\.\d{2}\.\d{2} \d{2}:\d{2}:\d{2}\.\d+\+\d{2}:\d{2} (System\.\w+Exception|.*Exception:)') {
        $ts = $ln.Substring(0, 19)
        $type = ($ln -split ' ', 3)[2]
        $frameList = @()
        $j = $i + 1
        while ($j -lt $lines.Count -and $frameList.Count -lt $Frames -and $lines[$j] -match '^\s+at ') {
            $frameList += $lines[$j].Trim()
            $j++
        }
        $blocks += [pscustomobject]@{ Time = $ts; Type = $type; Frames = $frameList }
    }
}
if ($Since) {
    $blocks = @($blocks | Where-Object { [datetime]::ParseExact($_.Time, $timeFmt, $inv) -ge $sinceTime })
}
if ($blocks.Count -eq 0) {
    Write-Host ('no exceptions found in ' + $Path) -ForegroundColor Yellow
    return
}

$show = @($blocks | Select-Object -Last $Last)
Write-Host ('file: ' + $Path) -ForegroundColor DarkGray
Write-Host ('exceptions: ' + $blocks.Count + '  (showing last ' + $show.Count + ')') -ForegroundColor Cyan
foreach ($b in $show) {
    Write-Host ''
    Write-Host ($b.Time + '  ' + $b.Type) -ForegroundColor Red
    foreach ($f in $b.Frames) { Write-Host ('    ' + $f) -ForegroundColor Gray }
}
