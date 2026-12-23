# Build the Linux server binary (serve + embedded panel) into dist/web/.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\web.ps1 `
#       [-Version v0.8.27] [-Commit 30f2000] [-ReleaseDate 2026-12-23]
param(
  [string]$Version = '',
  [string]$Commit = '',
  [string]$ReleaseDate = ''
)

. (Join-Path $PSScriptRoot 'common.ps1')

$root = Get-RepoRoot
Set-Location -LiteralPath $root

$ver = Get-BuildVersion $Version
$commit = Get-BuildCommit $Commit
$release = Get-BuildDate $ReleaseDate
$outDir = Join-Path $root 'dist/web'

Write-Host "[build] vite frontend"
Push-Location -LiteralPath (Join-Path $root 'frontend')
try {
  $code = Invoke-Stream 'npm' @('install')
  if ($code -eq 0) {
    $code = Invoke-Stream 'npm' @('run', 'build')
  }
} finally {
  Pop-Location
}
if ($code -ne 0) { Fail "frontend build failed" }

if (Test-Path -LiteralPath $outDir) {
  Remove-Item -LiteralPath $outDir -Recurse -Force
}
New-Item -ItemType Directory -Path $outDir -Force | Out-Null

$outName = 'fireneb-router-linux-amd64'
Write-Host "[build] dist/web/$outName"
$env:CGO_ENABLED = '0'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
$ldflags = "-s -w -X main.version=$ver -X main.commit=$commit -X main.releaseDate=$release"
$code = Invoke-Stream 'go' @(
  'build', '-trimpath',
  '-ldflags', $ldflags,
  '-o', (Join-Path $outDir $outName),
  '.'
)
if ($code -ne 0) { Fail "go build failed" }

$copies = @(
  'deploy/fireneb-router.service',
  'docs/WEB_DEPLOY.md',
  'docs/CONFIGURATION.md',
  'NOTICE.txt'
)
foreach ($rel in $copies) {
  $src = Join-Path $root $rel
  if (Test-Path -LiteralPath $src -PathType Leaf) {
    Copy-Item -LiteralPath $src -Destination $outDir -Force
  }
}

Write-Host "[ok] dist/web/"
exit 0
