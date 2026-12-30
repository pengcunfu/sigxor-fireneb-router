# Build the SigxorRouter NSIS installer (per-user install, no admin required).
# Prerequisite: run `make build` (or pass -SrcExe) so dist\SigxorRouter.exe exists.
# Output: dist\installer\SigxorRouter-Setup-<version>-win-x64.exe and its .sha256
# Usage: .\scripts\build-installer.ps1
#        .\scripts\build-installer.ps1 -SrcExe build\bin\SigxorRouter.exe
#        .\scripts\build-installer.ps1 -NsisExe 'C:\Program Files (x86)\NSIS\makensis.exe'
#
# Keep this script ASCII-only for Windows PowerShell 5.1.

param(
    [string]$SrcExe = '',
    [string]$OutputDir = '',
    [string]$NsisExe = ''
)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$appId = 'SigxorRouter'
$runtime = 'win-x64'

if (-not $SrcExe) { $SrcExe = Join-Path $root 'dist\SigxorRouter.exe' }
if (-not $OutputDir) { $OutputDir = Join-Path $root 'dist\installer' }
if (-not [System.IO.Path]::IsPathRooted($SrcExe)) { $SrcExe = Join-Path $root $SrcExe }
if (-not [System.IO.Path]::IsPathRooted($OutputDir)) { $OutputDir = Join-Path $root $OutputDir }

$versionPath = Join-Path $root 'VERSION'
# VERSION may carry a leading "v" (e.g. v0.8.38); NSIS needs x.y.z.
$semver = (Get-Content $versionPath -Raw).Trim().TrimStart('v')
if ($semver -notmatch '^\d+\.\d+\.\d+$') {
    Write-Error "VERSION '$semver' is not semver"
    exit 1
}
$version4 = "$semver.0"

$notice = Join-Path $root 'NOTICE'
$doc = Join-Path $root 'docs\CONFIGURATION.md'
$icon = Join-Path $root 'build\windows\icon.ico'
$nsi = Join-Path $root 'build\windows\installer\project.nsi'
foreach ($f in @($SrcExe, $notice, $doc, $icon, $nsi)) {
    if (-not (Test-Path -LiteralPath $f -PathType Leaf)) {
        Write-Error "Missing $f. Run 'make build' first."
        exit 1
    }
}

if (-not $NsisExe) {
    $candidates = @()
    if ($env:NSIS_DIR) { $candidates += (Join-Path $env:NSIS_DIR 'makensis.exe') }
    $cmd = Get-Command makensis.exe -ErrorAction SilentlyContinue
    if ($cmd) { $candidates += $cmd.Source }
    $candidates += @(
        (Join-Path ${env:ProgramFiles(x86)} 'NSIS\makensis.exe'),
        (Join-Path $env:ProgramFiles 'NSIS\makensis.exe')
    )
    $NsisExe = $candidates | Where-Object { $_ -and (Test-Path -LiteralPath $_) } | Select-Object -First 1
}
if (-not $NsisExe -or -not (Test-Path -LiteralPath $NsisExe -PathType Leaf)) {
    Write-Error "NSIS not found. Install NSIS 3.x (e.g. 'winget install NSIS.NSIS') or pass -NsisExe."
    exit 1
}

New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
$setupName = "$appId-Setup-$semver-$runtime.exe"
$outFile = Join-Path $OutputDir $setupName
if (Test-Path -LiteralPath $outFile) { Remove-Item -LiteralPath $outFile -Force }

$nsisArgs = @(
    "/DVERSION=$semver",
    "/DVERSION4=$version4",
    "/DSRC_EXE=$SrcExe",
    "/DSRC_NOTICE=$notice",
    "/DSRC_DOC=$doc",
    "/DICON_FILE=$icon",
    "/DOUTFILE=$outFile",
    '/V2',
    $nsi
)

Write-Host "Building installer $setupName ..."
& $NsisExe @nsisArgs
if ($LASTEXITCODE -ne 0) {
    Write-Error "makensis failed with exit code $LASTEXITCODE"
    exit $LASTEXITCODE
}
if (-not (Test-Path -LiteralPath $outFile -PathType Leaf)) {
    Write-Error "Installer not generated: $outFile"
    exit 1
}

$hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $outFile).Hash.ToLowerInvariant()
$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText("$outFile.sha256", "$hash  $setupName`n", $utf8NoBom)

$sizeMB = [math]::Round((Get-Item -LiteralPath $outFile).Length / 1MB, 2)
Write-Host "[ok] installer -> $outFile ($sizeMB MB)"
