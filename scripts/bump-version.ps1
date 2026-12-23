# Bump the patch component of VERSION (v0.8.22 -> v0.8.23) and keep
# wails.json info.productVersion in sync.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\bump-version.ps1 [-DryRun]
param(
  [switch]$DryRun
)

. (Join-Path $PSScriptRoot 'common.ps1')

$root = Get-RepoRoot
Set-Location -LiteralPath $root

$vf = Join-Path $root 'VERSION'
$wf = Join-Path $root 'wails.json'

if (-not (Test-Path -LiteralPath $vf -PathType Leaf)) { Fail "VERSION file not found: $vf" }

$raw = ([System.IO.File]::ReadAllText($vf)).Trim()
if (-not $raw) { Fail "VERSION file is empty: $vf" }

if ($raw -notmatch '^(v?)(\d+)\.(\d+)(?:\.(\d+))?$') {
  Fail "VERSION must be MAJOR.MINOR.PATCH: $raw"
}
$prefix = $Matches[1]
$major = $Matches[2]
$minor = $Matches[3]
$patch = 0
if ($Matches[4]) { $patch = [int]$Matches[4] }
$nextPatch = $patch + 1
$new = "$prefix$major.$minor.$nextPatch"

if ($DryRun) {
  Write-Host "[version] dry run: $raw -> $new"
  exit 0
}

[System.IO.File]::WriteAllText($vf, "$new`n", $script:Utf8NoBom)

if (Test-Path -LiteralPath $wf -PathType Leaf) {
  $json = [System.IO.File]::ReadAllText($wf)
  $replacement = '${1}' + "$major.$minor.$nextPatch" + '${2}'
  $updated = [regex]::Replace($json, '("productVersion"\s*:\s*")[^"]*(")', $replacement)
  if ($updated -ne $json) {
    [System.IO.File]::WriteAllText($wf, $updated, $script:Utf8NoBom)
  }
}

Write-Host "[version] $raw -> $new"
exit 0
