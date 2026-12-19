<#
.SYNOPSIS
Self-capturing desktop UI walkthrough for Ottr on Windows.

.DESCRIPTION
Drives a real `-tags e2e` Ottr window via `mygo-automation` while a separate
`cmd/ottr-capture` process records the Ottr window (or primary display) directly
to MP4 using Ottr's own Windows Graphics Capture + H.264/MP4 pipeline (no ffmpeg).

Always runs in an isolated temp APPDATA/LOCALAPPDATA; never touches real %APPDATA%\Ottr.

.EXAMPLE
powershell -ExecutionPolicy Bypass -File scripts/e2e-walkthrough.ps1 -Mode window
#>
param(
    [ValidateSet("window", "display")]
    [string]$Mode = "window",
    [string]$OutDir = "",
    [string]$CaptureBin = ""
)

$ErrorActionPreference = "Stop"

function Write-Section([string]$Title) {
    Write-Host ""
    Write-Host "== $Title"
}

$Repo = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
Push-Location $Repo

if ([string]::IsNullOrWhiteSpace($OutDir)) {
    $Work = Join-Path ([System.IO.Path]::GetTempPath()) ("ottr-walkthrough-" + [System.Guid]::NewGuid().ToString("N").Substring(0, 8))
} else {
    $Work = $OutDir
}
New-Item -ItemType Directory -Force -Path $Work | Out-Null
$Work = (Resolve-Path $Work).Path

$SandboxAppData = Join-Path $Work "appdata"
$SandboxLocal   = Join-Path $Work "localappdata"
$ShotsDir       = Join-Path $Work "screenshots"
$AppDir         = Join-Path $Work "app"
$BinDir         = Join-Path $Work "bin"
$StopFile       = Join-Path $Work "capture.stop"
$ReadyFile      = Join-Path $Work "capture.ready.json"
$SummaryFile    = Join-Path $Work "capture.summary.json"
$ChaptersFile   = Join-Path $Work "chapters.json"
$Mp4Path        = Join-Path $Work "walkthrough.mp4"
$AppLog         = Join-Path $Work "app.log"
$AppErrLog      = Join-Path $Work "app.err.log"
$CapLog         = Join-Path $Work "capture.log"
$CapErrLog      = Join-Path $Work "capture.err.log"

foreach ($d in @($SandboxAppData, $SandboxLocal, $ShotsDir, $AppDir, $BinDir)) {
    New-Item -ItemType Directory -Force -Path $d | Out-Null
}

# Pick an ephemeral local TCP port for MyGo automation on Windows.
$listener = [System.Net.Sockets.TcpListener]::new([System.Net.IPAddress]::Loopback, 0)
$listener.Start()
$port = $listener.LocalEndpoint.Port
$listener.Stop()
$SockAddr = "tcp:127.0.0.1:$port"

$AppProc = $null
$CapProc = $null
$Chapters = New-Object System.Collections.ArrayList
$StartTime = Get-Date

function Invoke-Auto {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$ArgsList)
    $prevApp = $env:APPDATA
    $prevLoc = $env:LOCALAPPDATA
    $prevEAP = $ErrorActionPreference
    $env:APPDATA = $SandboxAppData
    $env:LOCALAPPDATA = $SandboxLocal
    $ErrorActionPreference = "Continue"
    try {
        & $script:AutomationBin @ArgsList 2>$null
    } finally {
        $env:APPDATA = $prevApp
        $env:LOCALAPPDATA = $prevLoc
        $ErrorActionPreference = $prevEAP
    }
}

function Get-Snap {
    return (Invoke-Auto "snapshot" "--full") -join "`n"
}

function Test-HasText([string]$Needle) {
    $out = (Invoke-Auto "snapshot") -join "`n"
    return $out.Contains($Needle)
}

function Wait-Text([string]$Needle, [int]$TimeoutSec = 15) {
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ((Get-Date) -lt $deadline) {
        if (Test-HasText $Needle) { return $true }
        Start-Sleep -Milliseconds 250
    }
    return $false
}

function Press-Control([string]$Kind, [string]$Label) {
    $needle = "[$Kind] `"$Label`""
    for ($i = 0; $i -lt 25; $i++) {
        $lines = (Invoke-Auto "snapshot" "--full")
        foreach ($line in $lines) {
            if ($line.Contains($needle) -and $line -match 'id=([0-9]+)') {
                $id = $Matches[1]
                Invoke-Auto "press" "id=$id" "--settle" | Out-Null
                if ($LASTEXITCODE -eq 0) { return $true }
            }
        }
        Start-Sleep -Milliseconds 200
    }
    return $false
}

function Add-Chapter([string]$Slug, [string]$Title) {
    $elapsed = [int][Math]::Max(0, ((Get-Date) - $script:StartTime).TotalSeconds)
    [void]$script:Chapters.Add([PSCustomObject]@{
        slug        = $Slug
        title       = $Title
        elapsed_sec = $elapsed
    })
    $shotPath = Join-Path $ShotsDir "$Slug.png"
    Invoke-Auto "screenshot" $shotPath | Out-Null
    $mm = [int]($elapsed / 60)
    $ss = $elapsed % 60
    Write-Host ("[{0:D2}:{1:D2}] {2}" -f $mm, $ss, $Title)
}

try {
    Write-Section "tools & build"
    $cmd = Get-Command "mygo-automation" -ErrorAction SilentlyContinue
    if ($cmd) {
        $script:AutomationBin = $cmd.Source
    } else {
        $prevGoBin = $env:GOBIN
        $env:GOBIN = $BinDir
        try {
            go install github.com/egoist/mygo/plugins/automation/cmd/mygo-automation
        } finally {
            $env:GOBIN = $prevGoBin
        }
        $script:AutomationBin = Join-Path $BinDir "mygo-automation.exe"
    }
    Write-Host "automation cli: $script:AutomationBin"

    $env:CGO_ENABLED = "1"
    $AppExe = Join-Path $AppDir "OttrE2E.exe"
    go build -tags e2e -o $AppExe ./cmd/studio
    if ($LASTEXITCODE -ne 0) { throw "go build -tags e2e ./cmd/studio failed" }

    if ([string]::IsNullOrWhiteSpace($CaptureBin)) {
        $CaptureBin = Join-Path $BinDir "ottr-capture.exe"
        go build -o $CaptureBin ./cmd/ottr-capture
        if ($LASTEXITCODE -ne 0) { throw "go build ./cmd/ottr-capture failed" }
    }
    Write-Host "capture cli: $CaptureBin (mode=$Mode)"

    Write-Section "launch OttrE2E in isolated sandbox"
    $prevApp = $env:APPDATA
    $prevLoc = $env:LOCALAPPDATA
    $prevAuto = $env:MYGO_AUTOMATION
    $env:APPDATA = $SandboxAppData
    $env:LOCALAPPDATA = $SandboxLocal
    $env:MYGO_AUTOMATION = $SockAddr
    try {
        $AppProc = Start-Process -FilePath $AppExe -WorkingDirectory $Repo -RedirectStandardOutput $AppLog -RedirectStandardError $AppErrLog -PassThru
    } finally {
        $env:APPDATA = $prevApp
        $env:LOCALAPPDATA = $prevLoc
        $env:MYGO_AUTOMATION = $prevAuto
    }

    $connected = $false
    for ($i = 0; $i -lt 80; $i++) {
        if ($AppProc.HasExited) { throw "OttrE2E exited early (code $($AppProc.ExitCode)); see $AppErrLog" }
        Invoke-Auto "open" "--socket" $SockAddr | Out-Null
        if ($LASTEXITCODE -eq 0) { $connected = $true; break }
        Start-Sleep -Milliseconds 250
    }
    if (-not $connected) { throw "could not connect mygo-automation to $SockAddr" }

    Write-Section "start self-capture ($Mode)"
    $capArgs = @(
        "--out", $Mp4Path,
        "--fps", "30",
        "--cursor",
        "--wait-timeout", "20s",
        "--max-duration", "5m",
        "--stop-file", $StopFile,
        "--ready-file", $ReadyFile,
        "--summary-json", $SummaryFile
    )
    if ($Mode -eq "display") {
        $capArgs += "--display"
    } else {
        $capArgs += @("--window", "Ottr")
    }
    $CapProc = Start-Process -FilePath $CaptureBin -ArgumentList $capArgs -RedirectStandardOutput $CapLog -RedirectStandardError $CapErrLog -PassThru

    $ready = $false
    for ($i = 0; $i -lt 80; $i++) {
        if (Test-Path $ReadyFile) { $ready = $true; break }
        if ($CapProc.HasExited) {
            if (Test-Path $CapErrLog) { Get-Content $CapErrLog | Write-Host }
            throw "ottr-capture exited before capturing the first frame"
        }
        Start-Sleep -Milliseconds 250
    }
    if (-not $ready) { throw "ottr-capture did not capture a first frame in time" }
    $StartTime = Get-Date

    Write-Section "drive walkthrough"
    if (Test-HasText '[button] "Later"') {
        Add-Chapter "01-onboarding" "Onboarding"
        if (-not (Press-Control "button" "Later")) { throw "could not dismiss onboarding via Later" }
        Start-Sleep -Milliseconds 600
    }

    if (-not (Press-Control "button" "Settings")) { throw "could not open Settings" }
    if (-not (Wait-Text "Performance & logs" 10)) { throw "Settings did not render" }
    if (-not (Press-Control "tab" "Performance & logs")) { throw "could not open Performance & logs" }
    if (-not (Wait-Text "Performance monitor" 10)) { throw "Performance & logs did not render" }
    if (-not (Press-Control "switch" "Show performance monitor")) { throw "could not toggle Show performance monitor" }
    Start-Sleep -Milliseconds 800
    Add-Chapter "02-perf-monitor" "Enable Performance monitor"

    Press-Control "button" "Close" | Out-Null
    Start-Sleep -Milliseconds 400
    if (-not (Press-Control "button" "All Media")) { throw "could not navigate to All Media" }
    Start-Sleep -Milliseconds 800
    Add-Chapter "03-library" "Library"

    if (-not (Press-Control "button" "Record")) { throw "could not navigate to Record" }
    if (-not (Wait-Text "Start Recording" 15)) { throw "Record page did not appear" }
    Start-Sleep -Milliseconds 1000
    Add-Chapter "04-record" "Record"

    if (-not (Press-Control "button" "Voice Note")) { throw "could not navigate to Voice Note" }
    Start-Sleep -Milliseconds 800
    Add-Chapter "05-voice-note" "Voice Note"

    if (-not (Press-Control "button" "Live Subtitles")) { throw "could not navigate to Live Subtitles" }
    if (-not (Wait-Text "Live Subtitles" 10)) { throw "Live Subtitles page did not appear" }
    Start-Sleep -Milliseconds 800
    Add-Chapter "06-live-subtitles" "Live Subtitles"

    if (-not (Press-Control "button" "Practice")) { throw "could not navigate to Practice" }
    Start-Sleep -Milliseconds 800
    Add-Chapter "07-practice" "Practice"

    if (-not (Press-Control "button" "Virtual Mic")) { throw "could not navigate to Virtual Mic" }
    Start-Sleep -Milliseconds 800
    Add-Chapter "08-virtual-mic" "Virtual Mic"

    if (-not (Press-Control "button" "Settings")) { throw "could not reopen Settings" }
    foreach ($tab in @("General", "Speech", "TTS", "Translation & summary", "About", "Performance & logs")) {
        if (-not (Press-Control "tab" $tab)) { throw "could not open Settings tab $tab" }
        Start-Sleep -Milliseconds 500
    }
    Start-Sleep -Milliseconds 1000
    Add-Chapter "09-settings-perf-logs" "Settings & Performance logs"

    Write-Section "stop capture & shut down cleanly"
    Set-Content -Path $StopFile -Value "done"
    if (-not $CapProc.WaitForExit(15000)) {
        $CapProc.Kill()
        throw "ottr-capture did not finalize within 15s"
    }
    if ($CapProc.ExitCode -ne 0) {
        if (Test-Path $CapErrLog) { Get-Content $CapErrLog | Write-Host }
        throw "ottr-capture exited with code $($CapProc.ExitCode)"
    }
    $CapProc = $null

    $null = $AppProc.CloseMainWindow()
    if (-not $AppProc.WaitForExit(10000)) {
        $AppProc.Kill()
        throw "OttrE2E did not exit cleanly after CloseMainWindow()"
    }
    $appPid = $AppProc.Id
    $AppProc = $null

    $orphans = Get-CimInstance Win32_Process -Filter "ParentProcessId = $appPid" -ErrorAction SilentlyContinue
    if ($orphans) {
        throw "lingering child processes left by OttrE2E PID ${appPid}: $($orphans.Name -join ', ')"
    }

    $Chapters | ConvertTo-Json -Depth 4 | Set-Content -Path $ChaptersFile -Encoding UTF8

    if (-not (Test-Path $Mp4Path)) { throw "walkthrough MP4 was not written" }
    $size = (Get-Item $Mp4Path).Length
    if ($size -le 1024) { throw "walkthrough MP4 is unexpectedly small ($size bytes)" }

    Write-Host ""
    Write-Host "PASS: self-captured walkthrough complete"
    Write-Host "  output dir: $Work"
    Write-Host "  video:      $Mp4Path ($size bytes)"
    Write-Host "  chapters:   $ChaptersFile"
    Write-Host "  summary:    $SummaryFile"
} finally {
    if ($CapProc -and -not $CapProc.HasExited) {
        Set-Content -Path $StopFile -Value "cleanup" -ErrorAction SilentlyContinue
        if (-not $CapProc.WaitForExit(5000)) { $CapProc.Kill() }
    }
    if ($AppProc -and -not $AppProc.HasExited) {
        $null = $AppProc.CloseMainWindow()
        if (-not $AppProc.WaitForExit(3000)) { $AppProc.Kill() }
    }
    Pop-Location
}
