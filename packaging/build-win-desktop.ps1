# 细胞档案 CellArchive · Windows 桌面版打包
#
# 生成单文件 exe（浏览器模式：双击启动后端并自动打开浏览器），
# 并生成桌面快捷方式，用于 GitHub Release 分发。
#
# 不影响本地开发：本地照旧用 start.bat / python -m backend.serve。
#
# 用法（项目根目录）：
#   pwsh -File packaging\build-win-desktop.ps1
#
# 产物：
#   release\CellArchive.exe            单文件程序
#   release\CellArchive-win64.zip      分发包（exe + 说明 + 快捷方式脚本）

param(
    [string]$Name = 'CellArchive',
    [switch]$OneDir,
    [switch]$SkipFrontendBuild
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$venvPython = Join-Path $root '.venv\Scripts\python.exe'
if (-not (Test-Path $venvPython)) {
    throw "找不到虚拟环境：$venvPython`n请先运行 start.bat 创建 .venv"
}

Write-Host '[1/4] 检查依赖...' -ForegroundColor Cyan
& $venvPython -c "import PyInstaller" 2>$null
if ($LASTEXITCODE -ne 0) {
    throw "缺少 PyInstaller，请先执行：`n  .venv\Scripts\python.exe -m pip install pyinstaller"
}
Write-Host '  OK' -ForegroundColor Green

Write-Host '[2/4] 准备前端页面...' -ForegroundColor Cyan
$distIndex = Join-Path $root 'frontend\dist\index.html'
if (-not (Test-Path $distIndex)) {
    if ($SkipFrontendBuild) {
        throw '缺少 frontend\dist\index.html，且指定了 -SkipFrontendBuild'
    }
    Write-Host '  正在构建前端...' -ForegroundColor Yellow
    Push-Location (Join-Path $root 'frontend')
    try {
        & npm install --no-audit --no-fund
        if ($LASTEXITCODE -ne 0) { throw 'npm install 失败' }
        & npm run build
        if ($LASTEXITCODE -ne 0) { throw 'npm run build 失败' }
    } finally {
        Pop-Location
    }
}
if (-not (Test-Path $distIndex)) { throw '前端构建后仍找不到 frontend\dist\index.html' }
Write-Host '  OK' -ForegroundColor Green

Write-Host '[3/4] PyInstaller 打包（约 1-3 分钟）...' -ForegroundColor Cyan
$work = Join-Path $root '.build\pyinstaller-win'
$dist = Join-Path $root '.build\dist-win'
if (Test-Path $work) { Remove-Item -Recurse -Force $work }
if (Test-Path $dist) { Remove-Item -Recurse -Force $dist }
New-Item -ItemType Directory -Path $work -Force | Out-Null

$mode = if ($OneDir) { '--onedir' } else { '--onefile' }
$frontendDist = Join-Path $root 'frontend\dist'

$args = @(
    '--noconfirm', '--clean', $mode, '--windowed',
    '--name', $Name,
    '--add-data', "$frontendDist;frontend/dist",
    '--hidden-import', 'backend.services.experiments',
    '--hidden-import', 'backend.services.todos',
    '--hidden-import', 'backend.services.topics',
    '--hidden-import', 'backend.services.vials',
    '--hidden-import', 'backend.services.excelio',
    '--hidden-import', 'waitress',
    '--distpath', $dist,
    '--workpath', $work,
    '--specpath', $work,
    (Join-Path $root 'packaging\desktop.py')
)

& $venvPython -m PyInstaller @args
if ($LASTEXITCODE -ne 0) {
    throw "PyInstaller 打包失败，日志见 $work"
}
Write-Host '  OK' -ForegroundColor Green

Write-Host '[4/4] 整理产物与快捷方式...' -ForegroundColor Cyan
$releaseDir = Join-Path $root 'release'
if (-not (Test-Path $releaseDir)) { New-Item -ItemType Directory -Path $releaseDir -Force | Out-Null }

$built = if ($OneDir) { Join-Path $dist $Name } else { Join-Path $dist "$Name.exe" }
if (-not (Test-Path $built)) { throw "打包产物不存在：$built" }

# 单文件：直接拷 exe；目录模式：整个目录
$pkgDir = Join-Path $releaseDir "$Name-win64"
if (Test-Path $pkgDir) { Remove-Item -Recurse -Force $pkgDir }
New-Item -ItemType Directory -Path $pkgDir -Force | Out-Null
Copy-Item $built -Destination $pkgDir -Recurse

# 生成「创建桌面快捷方式」脚本：用户双击一次即可在桌面生成快捷方式
$shortcutScript = @'
@echo off
chcp 65001 >nul
setlocal
set "APP=%~dp0CellArchive.exe"
set "LINK=%USERPROFILE%\Desktop\细胞档案 CellArchive.lnk"
powershell -NoProfile -Command "$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%LINK%'); $s.TargetPath='%APP%'; $s.WorkingDirectory='%~dp0'; $s.Description='细胞档案 CellArchive'; $s.Save()"
if exist "%LINK%" (
    echo 已创建桌面快捷方式：细胞档案 CellArchive
) else (
    echo 创建快捷方式失败，可直接双击 CellArchive.exe 使用。
)
echo.
pause
'@
Set-Content -Path (Join-Path $pkgDir '创建桌面快捷方式.bat') -Value $shortcutScript -Encoding Default

# 附上使用说明
$readme = Join-Path $root 'packaging\README-win.txt'
if (Test-Path $readme) { Copy-Item $readme -Destination (Join-Path $pkgDir 'README.txt') -Force }

# 打包成 zip
$zipPath = Join-Path $releaseDir "$Name-win64.zip"
if (Test-Path $zipPath) { Remove-Item -Force $zipPath }
Compress-Archive -Path (Join-Path $pkgDir '*') -DestinationPath $zipPath -CompressionLevel Optimal

$sizeMb = [math]::Round((Get-Item $zipPath).Length / 1MB, 1)

Write-Host ''
Write-Host '打包完成' -ForegroundColor Green
Write-Host "  目录：$pkgDir"
Write-Host "  压缩包：$zipPath（$sizeMb MB）"
Write-Host ''
Write-Host '说明：'
Write-Host '  - 双击 CellArchive.exe 启动，会自动打开浏览器'
Write-Host '  - 想要桌面快捷方式：双击同目录的「创建桌面快捷方式.bat」'
Write-Host '  - 数据保存在 %APPDATA%\CellArchive\'
Write-Host '  - 首次打开如提示「Windows 已保护你的电脑」，点「更多信息 → 仍要运行」'
