# Upgrade a running SigxorRouter install in place:
#   stop current instance -> backup old exe -> replace -> start new exe.
# If the start fails, the old exe is restored and started again.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\upgrade.ps1 `
#       -From dist\SigxorRouter.exe `
#       -To D:\App\Tools\SigxorRouter\SigxorRouter.exe `
#       -Config D:\Data\Documents\FNSoftware\SigxorRouter\config.json [-DryRun]
#
# Windows only.
param(
  [string]$From = '',
  [string]$To = '',
  [string]$Config = '',
  [switch]$DryRun
)

. (Join-Path $PSScriptRoot 'common.ps1')

function Step([string]$Message) {
  Write-Host "[upgrade] $Message"
}

function Resolve-ArgPath([string]$Path) {
  if ([System.IO.Path]::IsPathRooted($Path)) {
    return [System.IO.Path]::GetFullPath($Path)
  }
  return [System.IO.Path]::GetFullPath((Join-Path (Get-Location).Path $Path))
}

if (-not $From) { Fail "-From is required" }
if (-not $To) { Fail "-To is required" }
if (-not $Config) { Fail "-Config is required" }

$fromPath = Resolve-ArgPath $From
$toPath = Resolve-ArgPath $To
$configPath = Resolve-ArgPath $Config
$toDir = Split-Path -Parent $toPath
$toName = Split-Path -Leaf $toPath
$bakPath = "$toPath.bak"

if (-not (Test-Path -LiteralPath $fromPath -PathType Leaf)) { Fail "new binary not found: $From" }
if (-not (Test-Path -LiteralPath $configPath -PathType Leaf)) { Fail "config file not found: $Config" }
if (-not (Test-Path -LiteralPath $toDir -PathType Container)) { Fail "target directory not found: $toDir" }

Step "new binary : $fromPath"
Step "target exe : $toPath"
Step "config     : $configPath"

if ($DryRun) {
  Step "dry run: would stop the running instance, backup to $bakPath, replace, then start"
  exit 0
}

# Return PIDs whose executable path is exactly $toPath.
function Get-TargetPids {
  $name = $toName.Replace("'", "''")
  $procs = Get-CimInstance Win32_Process -Filter "Name='$name'" -ErrorAction SilentlyContinue
  $ids = @()
  foreach ($p in $procs) {
    if (-not $p.ExecutablePath) { continue }
    try {
      $exePath = [System.IO.Path]::GetFullPath($p.ExecutablePath)
      if ($exePath -ieq $toPath) {
        $ids += [int]$p.ProcessId
      }
    } catch {}
  }
  return $ids
}

function Wait-Stopped {
  $i = 0
  while (@(Get-TargetPids).Count -gt 0) {
    $i++
    if ($i -gt 20) { Fail "process is still running after 10s: $toPath" }
    Start-Sleep -Milliseconds 500
  }
}

# 1) Stop the current instance. Prefer the app's own pid-file based stop,
#    then force-kill leftovers by exact path (e.g. started with `run` manually).
if (Test-Path -LiteralPath $toPath -PathType Leaf) {
  Step "stopping running instance"
  $stop = Invoke-Capture $toPath @('stop', '-c', $configPath)
  if ($stop.Code -eq 0) {
    Step "stopped via pid file"
  }
  $pids = @(Get-TargetPids)
  if ($pids.Count -gt 0) {
    Step ("force-killing remaining process(es): " + ($pids -join ' '))
    foreach ($procId in $pids) {
      Stop-Process -Id $procId -Force -ErrorAction SilentlyContinue
    }
    Wait-Stopped
  }
  if (@(Get-TargetPids).Count -gt 0) { Fail "could not stop the running instance" }
}

# 2) Back up the current exe (rolling single copy, same idea as config.json.bak).
if (Test-Path -LiteralPath $toPath -PathType Leaf) {
  try {
    Copy-Item -LiteralPath $toPath -Destination $bakPath -Force -ErrorAction Stop
  } catch {
    Fail "backup failed: $bakPath"
  }
  Step "backup: $bakPath"
}

# 3) Replace the exe, retrying briefly in case Windows still holds the file.
$replaced = $false
for ($n = 1; $n -le 5; $n++) {
  try {
    Copy-Item -LiteralPath $fromPath -Destination $toPath -Force -ErrorAction Stop
    $srcHash = (Get-FileHash -LiteralPath $fromPath -Algorithm SHA256).Hash
    $dstHash = (Get-FileHash -LiteralPath $toPath -Algorithm SHA256).Hash
    if ($srcHash -eq $dstHash) {
      $replaced = $true
      break
    }
  } catch {}
  Start-Sleep -Seconds 1
}
if (-not $replaced) {
  if (Test-Path -LiteralPath $bakPath -PathType Leaf) {
    Copy-Item -LiteralPath $bakPath -Destination $toPath -Force -ErrorAction SilentlyContinue
    Step "restored old exe after failed copy"
  }
  Fail "replace failed (target may be locked): $toPath"
}
Step "replaced: $toPath"

# 3.5) Sync docs beside the exe (CONFIGURATION.md / NOTICE) when shipped with the new binary.
$fromDir = Split-Path -Parent $fromPath
foreach ($f in @('CONFIGURATION.md', 'NOTICE')) {
  $src = Join-Path $fromDir $f
  $dst = Join-Path $toDir $f
  if (Test-Path -LiteralPath $src -PathType Leaf) {
    try {
      Copy-Item -LiteralPath $src -Destination $dst -Force -ErrorAction Stop
      Step "updated: $dst"
    } catch {}
  }
}
# Legacy notice file was NOTICE.txt; remove it after syncing NOTICE to avoid duplicates.
$legacyNotice = Join-Path $toDir 'NOTICE.txt'
if ((Test-Path -LiteralPath (Join-Path $toDir 'NOTICE') -PathType Leaf) -and (Test-Path -LiteralPath $legacyNotice -PathType Leaf)) {
  try {
    Remove-Item -LiteralPath $legacyNotice -Force -ErrorAction Stop
    Step "removed legacy: $legacyNotice"
  } catch {}
}

function Start-NewVersion([string]$ExePath) {
  $result = Invoke-Capture $ExePath @('start', '-c', $configPath)
  foreach ($line in $result.Output) { Write-Host $line }
  return $result.Code
}

# 4) Start the new version. On failure roll back to the backup and start it.
Step "starting new version"
if ((Start-NewVersion $toPath) -eq 0) {
  Step "status:"
  $status = Invoke-Capture $toPath @('status', '-c', $configPath)
  foreach ($line in $status.Output) {
    if ($line -match '后台进程|已运行|running|PID') { Write-Host $line }
  }
  $ver = Invoke-Capture $toPath @('version')
  foreach ($line in $ver.Output) { Write-Host $line }
  Step "done"
  exit 0
}

Step "start failed, rolling back"
if (Test-Path -LiteralPath $bakPath -PathType Leaf) {
  try {
    Copy-Item -LiteralPath $bakPath -Destination $toPath -Force -ErrorAction Stop
  } catch {
    Fail "rollback copy failed; backup is at $bakPath"
  }
  if ((Start-NewVersion $toPath) -eq 0) {
    Step "rolled back to previous version"
  } else {
    Fail "rollback start failed; backup is at $bakPath"
  }
} else {
  Fail "start failed and no backup exists: $toPath"
}
exit 1
