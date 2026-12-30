# Remove dist/, build/bin/ and publish/release/.
. (Join-Path $PSScriptRoot 'common.ps1')

$root = Get-RepoRoot
Set-Location -LiteralPath $root

foreach ($rel in @('dist', 'build/bin', 'publish/release')) {
  $path = Join-Path $root $rel
  if (Test-Path -LiteralPath $path) {
    Remove-Item -LiteralPath $path -Recurse -Force
  }
}

Write-Host "[ok] removed dist/, build/bin/ and publish/release/"
exit 0
