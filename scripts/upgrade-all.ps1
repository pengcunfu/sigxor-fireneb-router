# Full upgrade flow used by `make upgrade`:
#   bump VERSION (unless -Version is given) -> build -> in-place upgrade.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\upgrade-all.ps1 `
#       -From dist\SigxorRouter.exe `
#       -To D:\App\Tools\SigxorRouter\SigxorRouter.exe `
#       -Config D:\Data\Documents\FNSoftware\SigxorRouter\config.json `
#       [-Bump | -Version v0.9.0] [-Commit ...] [-ReleaseDate ...] [-DryRun]
param(
  [string]$From = '',
  [string]$To = '',
  [string]$Config = '',
  [string]$Version = '',
  [string]$Commit = '',
  [string]$ReleaseDate = '',
  [switch]$Bump,
  [switch]$DryRun
)

. (Join-Path $PSScriptRoot 'common.ps1')

if ($env:OS -ne 'Windows_NT') { Fail "make upgrade is Windows-only" }

$root = Get-RepoRoot
Set-Location -LiteralPath $root

if (-not $From) { $From = Join-Path $root 'dist/SigxorRouter.exe' }
if (-not $To) { Fail "-To is required" }
if (-not $Config) { Fail "-Config is required" }
if (-not $Bump -and -not $Version) { $Bump = $true }

if ($Bump) {
  & (Join-Path $PSScriptRoot 'bump-version.ps1')
  if ($LASTEXITCODE -ne 0) { Fail "version bump failed" }
}

$buildParams = @{}
if ($Version) { $buildParams['Version'] = $Version }
if ($Commit) { $buildParams['Commit'] = $Commit }
if ($ReleaseDate) { $buildParams['ReleaseDate'] = $ReleaseDate }
& (Join-Path $PSScriptRoot 'build.ps1') @buildParams
if ($LASTEXITCODE -ne 0) { Fail "build failed" }

if (-not (Test-Path -LiteralPath $From -PathType Leaf)) {
  Fail "build output missing: $From"
}

$upgradeParams = @{ From = $From; To = $To; Config = $Config }
if ($DryRun) { $upgradeParams['DryRun'] = $true }
& (Join-Path $PSScriptRoot 'upgrade.ps1') @upgradeParams
exit $LASTEXITCODE
