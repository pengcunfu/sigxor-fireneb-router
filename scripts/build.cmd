@echo off
rem 打包 Windows 版本到 dist\。优先走 wails build（含 Vue 前端）。
setlocal
cd /d "%~dp0.."

set "VERSION=%~1"
if not defined VERSION if exist VERSION set /p VERSION=<VERSION
if not defined VERSION for /f "delims=" %%v in ('git describe --tags --abbrev=0 2^>nul') do set "VERSION=%%v"
if not defined VERSION set "VERSION=dev"
set "COMMIT="
for /f "delims=" %%c in ('git rev-parse --short HEAD 2^>nul') do set "COMMIT=%%c"
set "RELEASE_DATE="
if not defined RELEASE_DATE for /f "delims=" %%d in ('powershell -NoProfile -Command "Get-Date -Format yyyy-MM-dd"') do set "RELEASE_DATE=%%d"

echo [1/3] wails build -^> build\bin\FirenebRouter.exe (version %VERSION%)
where wails >nul 2>&1
if errorlevel 1 (
  echo wails CLI not found, fallback to vite + go build
  goto :gobuild
)

if exist dist rmdir /s /q dist
mkdir dist
wails build -devtools -trimpath -ldflags "-X main.version=%VERSION% -X main.commit=%COMMIT% -X main.releaseDate=%RELEASE_DATE%" -o FirenebRouter.exe
if errorlevel 1 (
  echo wails build failed, fallback to vite + go build
  goto :gobuild
)
if exist build\bin\FirenebRouter.exe (
  copy /y build\bin\FirenebRouter.exe dist\FirenebRouter.exe >nul || exit /b 1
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
go build -trimpath -tags devtools -ldflags "-H windowsgui -X main.version=%VERSION% -X main.commit=%COMMIT% -X main.releaseDate=%RELEASE_DATE%" -o dist\FirenebRouter.exe .
if errorlevel 1 (
  echo build failed
  exit /b 1
)

:afterbuild
echo [2/3] copy config.json
if exist config.json (
  copy /y config.json dist\ >nul
  if exist build\bin\ mkdir build\bin 2>nul
  if exist build\bin\ copy /y config.json build\bin\ >nul
) else (
  echo   config.json not found: run "dist\FirenebRouter.exe gen-config" first
)

echo [3/3] copy docs
if exist docs\CONFIGURATION.md (
  copy /y docs\CONFIGURATION.md dist\ >nul
  echo   CONFIGURATION.md -^> dist\
) else (
  echo   docs\CONFIGURATION.md not found, skipped
)
if exist NOTICE.txt (
  copy /y NOTICE.txt dist\ >nul
  echo   NOTICE.txt -^> dist\
) else (
  echo   NOTICE.txt not found, skipped
)

echo.
echo Build OK. dist\ contains:
dir /b dist
endlocal
