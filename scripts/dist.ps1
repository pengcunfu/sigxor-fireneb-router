# Cross-compile the 4 target platforms into dist/.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\dist.ps1 `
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
$platforms = @('windows/amd64', 'linux/amd64', 'darwin/amd64', 'darwin/arm64')
$dist = Join-Path $root 'dist'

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

if (Test-Path -LiteralPath $dist) {
  Remove-Item -LiteralPath $dist -Recurse -Force
}
New-Item -ItemType Directory -Path $dist | Out-Null

foreach ($p in $platforms) {
  $parts = $p.Split('/')
  $goos = $parts[0]
  $goarch = $parts[1]
  $ext = ''
  if ($goos -eq 'windows') { $ext = '.exe' }
  $outName = "FirenebRouter-$goos-$goarch$ext"
  $ldflags = "-s -w -X main.version=$ver -X main.commit=$commit -X main.releaseDate=$release"
  if ($goos -eq 'windows') { $ldflags = "$ldflags -H windowsgui" }
  Write-Host "[build] dist/$outName"

  $env:CGO_ENABLED = '0'
  $env:GOOS = $goos
  $env:GOARCH = $goarch
  $code = Invoke-Stream 'go' @(
    'build', '-trimpath',
    '-ldflags', $ldflags,
    '-o', (Join-Path $dist $outName),
    '.'
  )
  if ($code -ne 0) { Fail "go build failed for $p" }
}

$doc = Join-Path $root 'docs/CONFIGURATION.md'
if (Test-Path -LiteralPath $doc -PathType Leaf) {
  Copy-Item -LiteralPath $doc -Destination $dist -Force
  Write-Host "[ok] CONFIGURATION.md -> dist/"
} else {
  Write-Host "[skip] docs/CONFIGURATION.md not found"
}

$notice = Join-Path $root 'NOTICE.txt'
if (Test-Path -LiteralPath $notice -PathType Leaf) {
  Copy-Item -LiteralPath $notice -Destination $dist -Force
  Write-Host "[ok] NOTICE.txt -> dist/"
} else {
  Write-Host "[skip] NOTICE.txt not found"
}

Write-Host "[ok] $($platforms.Count) platforms -> dist/"
exit 0
