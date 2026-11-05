@echo off
rem 打包 Windows 版本到 dist\。优先走 wails build（含 Vue 前端）。
setlocal
cd /d "%~dp0.."

set "VERSION=%~1"
if not defined VERSION for /f "delims=" %%v in ('git describe --tags --always --dirty 2^>nul') do set "VERSION=%%v"
if not defined VERSION set "VERSION=dev"
set "COMMIT="
for /f "delims=" %%c in ('git rev-parse --short HEAD 2^>nul') do set "COMMIT=%%c"

echo [1/3] wails build -^> build\bin\fireneb-router.exe (version %VERSION%)
where wails >nul 2>&1
if errorlevel 1 (
  echo wails CLI not found, fallback to vite + go build
  goto :gobuild
)

if exist dist rmdir /s /q dist
mkdir dist
wails build -devtools -trimpath -ldflags "-X main.version=%VERSION% -X main.commit=%COMMIT%" -o fireneb-router.exe
if errorlevel 1 (
  echo wails build failed, fallback to vite + go build
  goto :gobuild
)
if exist build\bin\fireneb-router.exe (
  copy /y build\bin\fireneb-router.exe dist\fireneb-router.exe >nul || exit /b 1
) else (
  echo wails output not found under build\bin
  goto :gobuild
)
goto :afterbuild

:gobuild
echo [fallback] npm run build
pushd frontend
call npm install || exit /b 1
call npm run build || exit /b 1
popd
if exist dist rmdir /s /q dist
mkdir dist
go build -trimpath -tags devtools -ldflags "-H windowsgui -X main.version=%VERSION% -X main.commit=%COMMIT%" -o dist\fireneb-router.exe .
if errorlevel 1 (
  echo build failed
  exit /b 1
)

:afterbuild
echo [2/3] copy launchers
copy /y scripts\claude-fireneb-router.cmd dist\ >nul || exit /b 1
copy /y scripts\claude-fireneb-router.json dist\ >nul || exit /b 1
copy /y scripts\codex-fireneb-router.cmd dist\ >nul || exit /b 1

echo [3/3] copy config.json
if exist config.json (
  copy /y config.json dist\ >nul
  if exist build\bin\ mkdir build\bin 2>nul
  if exist build\bin\ copy /y config.json build\bin\ >nul
) else (
  echo   config.json not found: run "dist\fireneb-router.exe gen-config" first
)

echo.
echo Build OK. dist\ contains:
dir /b dist
endlocal
