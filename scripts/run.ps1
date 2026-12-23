# Dev mode (wails dev). Uses its own port so it can run beside the installed
# build, reads the repo-root config.json, and allows multiple instances.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\run.ps1 [-Listen 127.0.0.1:4179]
param(
  [string]$Listen = '127.0.0.1:4179'
)

. (Join-Path $PSScriptRoot 'common.ps1')

$root = Get-RepoRoot
Set-Location -LiteralPath $root

if (-not (Get-Command wails -ErrorAction SilentlyContinue)) {
  Fail "wails not found"
}

Write-Host "[run] wails dev (dev listen $Listen, multi-instance allowed)"
$env:FIRENEB_ROUTER_DEV_LISTEN = $Listen
$code = Invoke-Stream 'wails' @('dev')
exit $code
