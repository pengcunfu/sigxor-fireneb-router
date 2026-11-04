@echo off
rem 打包 Windows 版本到 dist\。Makefile 的 build 目标也走这里。
setlocal
cd /d "%~dp0.."

rem 版本号优先取第一个参数，否则用 git describe。
set "VERSION=%~1"
if not defined VERSION for /f "delims=" %%v in ('git describe --tags --always --dirty 2^>nul') do set "VERSION=%%v"
if not defined VERSION set "VERSION=dev"
set "COMMIT="
for /f "delims=" %%c in ('git rev-parse --short HEAD 2^>nul') do set "COMMIT=%%c"

echo [1/3] go build -^> dist\fireneb-router.exe (version %VERSION%, windowsgui)
if exist dist rmdir /s /q dist
mkdir dist
rem -H windowsgui: desktop subsystem, no console on double-click; icon from rsrc_windows_amd64.syso
go build -trimpath -ldflags "-H windowsgui -X main.version=%VERSION% -X main.commit=%COMMIT%" -o dist\fireneb-router.exe ./cmd/ccproxy
if errorlevel 1 (
  echo build failed
  exit /b 1
)

echo [2/3] copy launchers
copy /y scripts\claude-fireneb-router.cmd dist\ >nul || exit /b 1
copy /y scripts\claude-fireneb-router.json dist\ >nul || exit /b 1
copy /y scripts\codex-fireneb-router.cmd dist\ >nul || exit /b 1

echo [3/3] copy config.json
if exist config.json (
  copy /y config.json dist\ >nul
) else (
  echo   config.json not found: run "dist\fireneb-router.exe gen-config" first
)

echo.
echo Build OK. dist\ contains:
dir /b dist
echo.
echo Runtime files are created next to config.json: fireneb-router.log, fireneb-router-calls.jsonl, fireneb-router-config.pid
endlocal
