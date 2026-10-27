@echo off
setlocal
cd /d "%~dp0"

rem Version comes from the first argument, otherwise from git describe.
set "VERSION=%~1"
if not defined VERSION for /f "delims=" %%v in ('git describe --tags --always --dirty 2^>nul') do set "VERSION=%%v"
if not defined VERSION set "VERSION=dev"
set "COMMIT="
for /f "delims=" %%c in ('git rev-parse --short HEAD 2^>nul') do set "COMMIT=%%c"

echo [1/3] go build -^> dist\ccproxy.exe (version %VERSION%)
if exist dist rmdir /s /q dist
mkdir dist
go build -trimpath -ldflags "-X main.version=%VERSION% -X main.commit=%COMMIT%" -o dist\ccproxy.exe .
if errorlevel 1 (
  echo build failed
  exit /b 1
)

echo [2/3] copy launchers
copy /y claude-ccproxy.cmd dist\ >nul || exit /b 1
copy /y claude-ccproxy.json dist\ >nul || exit /b 1
copy /y codex-ccproxy.cmd dist\ >nul || exit /b 1

echo [3/3] copy config.json
if exist config.json (
  copy /y config.json dist\ >nul
) else (
  echo   config.json not found: run "dist\ccproxy.exe gen-config" first
)

echo.
echo Build OK. dist\ contains:
dir /b dist
echo.
echo Runtime files are created next to config.json: ccproxy.log, ccproxy-calls.jsonl, ccproxy-config.pid
endlocal
