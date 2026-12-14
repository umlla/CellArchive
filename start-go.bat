@echo off
chcp 65001 >nul
setlocal EnableExtensions
cd /d "%~dp0"

title CellArchive

echo ============================================================
echo   CellArchive 4.0 - Cell Culture Manager
echo ============================================================
echo.

set "APP=.tools\build\CellArchive.exe"

if not exist "%APP%" (
    echo [ERROR] Program not found: %APP%
    echo.
    echo Build it first:
    echo   .tools\go\bin\go.exe build -o .tools\build\CellArchive.exe .\cmd\celltracker
    echo.
    pause
    exit /b 1
)

echo Starting...
echo Open http://127.0.0.1:18600 in your browser if it does not open automatically.
echo.
echo Close this window to stop the service.
echo.

"%APP%"

echo.
echo Service stopped.
pause
