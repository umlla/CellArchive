# Build the Windows one-click release (single exe, no personal data).
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File packaging\build-release.ps1
#
# Output: release\CellArchive-<version>-win64.zip
#   Unzip and double-click CellArchive.exe.
#
# IMPORTANT: this script copies only an explicit whitelist of files.
# It never copies data/, backups/, *.db, config.json or any other
# file that could contain personal data.

param(
    [string]$Version = '4.0.0'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (-not $go -and (Test-Path (Join-Path $root '.tools\go\bin\go.exe'))) {
    $go = Join-Path $root '.tools\go\bin\go.exe'
}
if (-not $go) {
    Write-Host 'Go not found. Install Go 1.26+ or extract it to .tools\go' -ForegroundColor Red
    exit 1
}

if (-not $env:GOCACHE) { $env:GOCACHE = Join-Path $root '.tools\gocache' }
if (-not $env:GOMODCACHE) { $env:GOMODCACHE = Join-Path $root '.tools\gomodcache' }
if (-not $env:GOPATH) { $env:GOPATH = Join-Path $root '.tools\gopath' }

# ---------- 1. frontend must be prebuilt ----------
$distDir = Join-Path $root 'web\dist'
if (-not (Test-Path (Join-Path $distDir 'index.html'))) {
    Write-Host 'Missing web\dist\index.html. Build the frontend first:' -ForegroundColor Red
    Write-Host '  cd frontend; npm install; npm run build' -ForegroundColor Yellow
    Write-Host '  then copy frontend\dist -> web\dist' -ForegroundColor Yellow
    exit 1
}

# ---------- 2. compile single-file exe (frontend embedded) ----------
Write-Host '[1/3] Compiling CellArchive.exe ...' -ForegroundColor Cyan
$stage = Join-Path $root 'release\_stage'
if (Test-Path $stage) { Remove-Item $stage -Recurse -Force }
New-Item -ItemType Directory -Force -Path $stage | Out-Null

$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'

& $go build -trimpath -ldflags '-s -w' -o (Join-Path $stage 'CellArchive.exe') .\cmd\celltracker
if ($LASTEXITCODE -ne 0) {
    Write-Host 'Build failed.' -ForegroundColor Red
    exit 1
}

# ---------- 3. copy whitelisted docs only ----------
Write-Host '[2/3] Copying documentation ...' -ForegroundColor Cyan

# README.txt 里的版本号从 AppVersion 自动同步，避免忘了改
$configGo = Join-Path $root 'internal\app\config.go'
$appVersion = $null
if (Test-Path $configGo) {
    $match = Select-String -Path $configGo -Pattern 'AppVersion\s*=\s*"([^"]+)"' | Select-Object -First 1
    if ($match -and $match.Matches.Count -gt 0) {
        $appVersion = $match.Matches[0].Groups[1].Value
    }
}
if ($appVersion -and $appVersion -ne $Version) {
    Write-Host "    note: AppVersion in config.go is $appVersion (param was $Version), using $appVersion"
    $Version = $appVersion
}

$readmeSrc = Join-Path $root 'packaging\README-win.txt'
$readmeText = Get-Content $readmeSrc -Raw -Encoding UTF8
$readmeText = $readmeText -replace '细胞档案 CellArchive \d+\.\d+\.\d+', "细胞档案 CellArchive $Version"
$readmeText | Set-Content (Join-Path $stage 'README.txt') -Encoding UTF8 -NoNewline

$whitelist = @(
    @{ From = 'LICENSE';             To = 'LICENSE' },
    @{ From = 'config.example.json'; To = 'config.example.json' }
)
foreach ($item in $whitelist) {
    $src = Join-Path $root $item.From
    if (-not (Test-Path $src)) {
        Write-Host "Missing file: $($item.From)" -ForegroundColor Red
        exit 1
    }
    Copy-Item $src (Join-Path $stage $item.To) -Force
}

# ---------- 4. safety checks ----------
Write-Host '[3/3] Safety checks ...' -ForegroundColor Cyan
$forbidden = Get-ChildItem $stage -Recurse -File | Where-Object {
    ($_.Extension -in '.db', '.sqlite', '.sqlite3', '.log', '.wal', '.shm') -or
    ($_.Name -in 'config.json', '.secret_key', 'migration-report.json')
}
if ($forbidden) {
    Write-Host 'Forbidden files detected in package:' -ForegroundColor Red
    $forbidden | ForEach-Object { Write-Host "  $($_.FullName)" -ForegroundColor Red }
    exit 1
}

# 敏感词检查：确保发行包里没有混入本地数据痕迹。
# 默认词表是通用占位；如需检查自定义前缀，可设置环境变量
# RELEASE_SENSITIVE_WORDS="前缀A,前缀B"（不要写进仓库）。
$textFiles = Get-ChildItem $stage -Recurse -File | Where-Object { $_.Extension -in '.txt', '.json', '.md' }
$sensitive = @()
if ($env:RELEASE_SENSITIVE_WORDS) {
    $sensitive = $env:RELEASE_SENSITIVE_WORDS -split ',' | ForEach-Object { $_.Trim() } | Where-Object { $_ }
}
if ($sensitive.Count -gt 0) {
    foreach ($file in $textFiles) {
        $content = Get-Content $file.FullName -Raw -ErrorAction SilentlyContinue
        if (-not $content) { continue }
        foreach ($word in $sensitive) {
            if ($content -match [regex]::Escape($word)) {
                Write-Host "Sensitive word '$word' found in $($file.Name)" -ForegroundColor Red
                exit 1
            }
        }
    }
    Write-Host "    checked $($sensitive.Count) custom keyword(s)"
} else {
    Write-Host '    no custom keyword list set (RELEASE_SENSITIVE_WORDS), skipped'
}

# ---------- 5. zip ----------
$release = Join-Path $root 'release'
$zipPath = Join-Path $release "CellArchive-$Version-win64.zip"
if (Test-Path $zipPath) { Remove-Item $zipPath -Force }

Add-Type -AssemblyName System.IO.Compression, System.IO.Compression.FileSystem
$zip = [IO.Compression.ZipFile]::Open($zipPath, [IO.Compression.ZipArchiveMode]::Create)
try {
    Get-ChildItem $stage -Recurse -File | ForEach-Object {
        $relative = $_.FullName.Substring($stage.Length).TrimStart('\', '/').Replace('\', '/')
        $entry = $zip.CreateEntry($relative, [IO.Compression.CompressionLevel]::Optimal)
        $entry.ExternalAttributes = [int]0x81A40000
        $input = [IO.File]::OpenRead($_.FullName)
        $output = $entry.Open()
        try { $input.CopyTo($output) } finally { $output.Dispose(); $input.Dispose() }
    }
} finally {
    $zip.Dispose()
}

$sizeMb = [math]::Round((Get-Item $zipPath).Length / 1MB, 1)
$hash = (Get-FileHash $zipPath -Algorithm SHA256).Hash.ToLower()

Remove-Item $stage -Recurse -Force

Write-Host ''
Write-Host 'Build complete' -ForegroundColor Green
Write-Host "  File:   $zipPath"
Write-Host "  Size:   $sizeMb MB"
Write-Host "  SHA256: $hash"
Write-Host ''
Write-Host 'Package contents:' -ForegroundColor Cyan
Write-Host '  CellArchive.exe      single-file program (frontend embedded)'
Write-Host '  README.txt           usage guide'
Write-Host '  LICENSE              license'
Write-Host '  config.example.json  config template (not used by default)'
Write-Host ''
Write-Host 'User data lives in %APPDATA%\CellArchive\, not in the program folder.' -ForegroundColor Cyan
