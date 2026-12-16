@echo off
chcp 65001 >nul
setlocal EnableExtensions
cd /d "%~dp0"

title 细胞档案 CellArchive v4 · 细胞培养与实验管理

echo ============================================================
echo   细胞档案 CellArchive v4 · 细胞培养与实验管理
echo ============================================================
echo.

set "APP=release\CellArchive-win64\CellArchive.exe"
if not exist "%APP%" set "APP=.tools\build\CellArchive.exe"

if not exist "%APP%" (
    echo 没有找到 CellArchive.exe。
    echo.
    echo 请先编译：
    echo   .tools\go\bin\go.exe build -o .tools\build\CellArchive.exe .\cmd\celltracker
    echo 或者解压 release\CellArchive-*-win64.zip 到 release\CellArchive-win64\
    echo.
    pause
    exit /b 1
)

echo 启动中...
echo 浏览器没自动打开的话，手动访问 http://127.0.0.1:18600/
echo 关闭本窗口即退出程序。
echo.

"%APP%"

echo.
echo 服务已停止。
pause
