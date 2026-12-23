# Build dist\FirenebRouter.exe locally with version stamp.
# Prefers wails build; falls back to vite build + go build -H windowsgui.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build.ps1 `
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
$isWindows = ($env:OS -eq 'Windows_NT')
$ext = ''
if ($isWindows) { $ext = '.exe' }
$binName = "FirenebRouter$ext"
$dist = Join-Path $root 'dist'

if (Test-Path -LiteralPath $dist) {
  Remove-Item -LiteralPath $dist -Recurse -Force
}
New-Item -ItemType Directory -Path $dist | Out-Null

$ldflags = "-X main.version=$ver -X main.commit=$commit -X main.releaseDate=$release"
$wails = Get-Command wails -ErrorAction SilentlyContinue

if ($wails) {
  Write-Host "[build] wails -> dist/$binName ($ver, $release)"
  $code = Invoke-Stream 'wails' @(
    'build', '-devtools', '-trimpath',
    '-ldflags', $ldflags,
    '-o', "FirenebRouter$ext"
  )
  if ($code -ne 0) { Fail "wails build failed" }

  $built = Join-Path $root "build/bin/$binName"
  $builtNoExt = Join-Path $root 'build/bin/FirenebRouter'
  if (Test-Path -LiteralPath $built -PathType Leaf) {
    Copy-Item -LiteralPath $built -Destination (Join-Path $dist $binName) -Force
  } elseif (Test-Path -LiteralPath $builtNoExt -PathType Leaf) {
    Copy-Item -LiteralPath $builtNoExt -Destination (Join-Path $dist $binName) -Force
  } else {
    Fail "wails output missing"
  }
} else {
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

  $goLdflags = $ldflags
  if ($isWindows) { $goLdflags = "$goLdflags -H windowsgui" }
  Write-Host "[build] go -> dist/$binName ($ver)"
  $code = Invoke-Stream 'go' @(
    'build', '-trimpath', '-tags', 'devtools',
    '-ldflags', $goLdflags,
    '-o', (Join-Path $dist $binName),
    '.'
  )
  if ($code -ne 0) { Fail "go build failed" }
}

$cfg = Join-Path $root 'config.json'
if (Test-Path -LiteralPath $cfg -PathType Leaf) {
  Copy-Item -LiteralPath $cfg -Destination $dist -Force
} else {
  Write-Host "[skip] config.json not found: run dist/$binName gen-config"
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

Write-Host "[ok] dist/"
exit 0
