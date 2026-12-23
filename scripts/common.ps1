# Shared helpers for the PowerShell scripts under scripts/.
# Force UTF-8 on both sides of the console boundary so Chinese output from Go
# binaries and build tools is decoded and displayed correctly on Windows.
$script:Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
try { [Console]::OutputEncoding = $script:Utf8NoBom } catch {}
try { $OutputEncoding = $script:Utf8NoBom } catch {}

function Get-RepoRoot {
  return (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
}

function Fail([string]$Message) {
  Write-Host "[error] $Message"
  exit 1
}

function Convert-NativeLine($item) {
  if ($item -is [System.Management.Automation.ErrorRecord]) {
    return $item.Exception.Message
  }
  return "$item"
}

# Run a native command with stdout/stderr piped through PowerShell.
# The child therefore writes raw UTF-8 bytes into a pipe (decoded here with the
# UTF-8 OutputEncoding set above) instead of hitting the console code page.
function Invoke-Stream {
  param(
    [Parameter(Mandatory = $true)][string]$FilePath,
    [string[]]$Arguments = @()
  )
  & $FilePath @Arguments 2>&1 | ForEach-Object {
    Write-Host (Convert-NativeLine $_)
  }
  return $LASTEXITCODE
}

# Same as Invoke-Stream but collects output lines instead of printing them.
function Invoke-Capture {
  param(
    [Parameter(Mandatory = $true)][string]$FilePath,
    [string[]]$Arguments = @()
  )
  $lines = @()
  & $FilePath @Arguments 2>&1 | ForEach-Object {
    $lines += Convert-NativeLine $_
  }
  $code = $LASTEXITCODE
  return @{ Code = $code; Output = $lines }
}

function Get-BuildVersion([string]$Version) {
  if ($Version) { return $Version }
  $vf = Join-Path (Get-RepoRoot) 'VERSION'
  if (Test-Path -LiteralPath $vf) {
    $v = ([System.IO.File]::ReadAllText($vf)).Trim()
    if ($v) { return $v }
  }
  $r = Invoke-Capture 'git' @('describe', '--tags', '--abbrev=0')
  if ($r.Code -eq 0 -and $r.Output.Count -gt 0) {
    $v = ($r.Output[0]).Trim()
    if ($v) { return $v }
  }
  return 'dev'
}

function Get-BuildCommit([string]$Commit) {
  if ($Commit) { return $Commit }
  $r = Invoke-Capture 'git' @('rev-parse', '--short', 'HEAD')
  if ($r.Code -eq 0 -and $r.Output.Count -gt 0) {
    $c = ($r.Output[0]).Trim()
    if ($c) { return $c }
  }
  return ''
}

function Get-BuildDate([string]$ReleaseDate) {
  if ($ReleaseDate) { return $ReleaseDate }
  return (Get-Date).ToString('yyyy-MM-dd')
}
