# Remove dist/ and build/bin/.
. (Join-Path $PSScriptRoot 'common.ps1')

$root = Get-RepoRoot
Set-Location -LiteralPath $root

foreach ($rel in @('dist', 'build/bin')) {
  $path = Join-Path $root $rel
  if (Test-Path -LiteralPath $path) {
    Remove-Item -LiteralPath $path -Recurse -Force
  }
}

Write-Host "[ok] removed dist/ and build/bin/"
exit 0
