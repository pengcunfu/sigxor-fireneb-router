#!/usr/bin/env sh
# Upgrade a running FirenebRouter install in place:
#   stop current instance -> backup old exe -> replace -> start new exe.
# If the start fails, the old exe is restored and started again.
#
# Usage:
#   sh scripts/upgrade.sh --from dist/FirenebRouter.exe \
#       --to D:/App/Tools/FirenebRouter/FirenebRouter.exe \
#       --config D:/App/Tools/FirenebRouter/config.json [--dry-run]
#
# Windows only. All messages stay ASCII so Git Bash / cmd consoles print cleanly.
set -u

FROM=""
TO=""
CONFIG=""
DRY=0

while [ $# -gt 0 ]; do
  case "$1" in
    --from)    FROM="$2"; shift 2 ;;
    --to)      TO="$2"; shift 2 ;;
    --config)  CONFIG="$2"; shift 2 ;;
    --dry-run) DRY=1; shift ;;
    -h|--help)
      sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//'
      exit 0 ;;
    *) echo "[error] unknown argument: $1" >&2; exit 2 ;;
  esac
done

fail() { echo "[error] $*" >&2; exit 1; }
step() { echo "[upgrade] $*"; }

[ -n "$FROM" ] || fail "--from is required"
[ -f "$FROM" ] || fail "new binary not found: $FROM"
[ -n "$TO" ] || fail "--to is required"
[ -n "$CONFIG" ] || fail "--config is required"
[ -f "$CONFIG" ] || fail "config file not found: $CONFIG"
[ -d "$(dirname "$TO")" ] || fail "target directory not found: $(dirname "$TO")"

TO_NAME=$(basename "$TO")
BAK="$TO.bak"

step "new binary : $FROM"
step "target exe : $TO"
step "config     : $CONFIG"

if [ "$DRY" = "1" ]; then
  step "dry run: would stop the running instance, backup to $BAK, replace, then start"
  exit 0
fi

# Return PIDs whose executable path is exactly $TO (forward/back slash tolerant).
find_pids() {
  powershell -NoProfile -Command \
    "\$t=[System.IO.Path]::GetFullPath('$TO'); Get-CimInstance Win32_Process -Filter \"Name='$TO_NAME'\" | Where-Object { \$_.ExecutablePath -and ([System.IO.Path]::GetFullPath(\$_.ExecutablePath) -ieq \$t) } | ForEach-Object { \$_.ProcessId }" \
    2>/dev/null | tr -d '\r'
}

wait_stopped() {
  i=0
  while [ -n "$(find_pids)" ]; do
    i=$((i + 1))
    [ "$i" -gt 20 ] && fail "process is still running after 10s: $TO"
    sleep 0.5
  done
}

# 1) Stop the current instance. Prefer the app's own pid-file based stop,
#    then force-kill leftovers by exact path (e.g. started with `run` manually).
if [ -f "$TO" ]; then
  step "stopping running instance"
  if "$TO" stop -c "$CONFIG" >/dev/null 2>&1; then
    step "stopped via pid file"
  fi
  if [ -n "$(find_pids)" ]; then
    step "force-killing remaining process(es): $(find_pids | tr '\n' ' ')"
    powershell -NoProfile -Command \
      "\$t=[System.IO.Path]::GetFullPath('$TO'); Get-CimInstance Win32_Process -Filter \"Name='$TO_NAME'\" | Where-Object { \$_.ExecutablePath -and ([System.IO.Path]::GetFullPath(\$_.ExecutablePath) -ieq \$t) } | ForEach-Object { Stop-Process -Id \$_.ProcessId -Force }" \
      >/dev/null 2>&1
    wait_stopped
  fi
  [ -n "$(find_pids)" ] && fail "could not stop the running instance"
fi

# 2) Back up the current exe (rolling single copy, same idea as config.json.bak).
if [ -f "$TO" ]; then
  cp -f "$TO" "$BAK" || fail "backup failed: $BAK"
  step "backup: $BAK"
fi

# 3) Replace the exe, retrying briefly in case Windows still holds the file.
replaced=0
for n in 1 2 3 4 5; do
  if cp -f "$FROM" "$TO" 2>/dev/null && cmp -s "$FROM" "$TO"; then
    replaced=1
    break
  fi
  sleep 1
done
if [ "$replaced" != "1" ]; then
  if [ -f "$BAK" ]; then
    cp -f "$BAK" "$TO" >/dev/null 2>&1
    step "restored old exe after failed copy"
  fi
  fail "replace failed (target may be locked): $TO"
fi
step "replaced: $TO"

# 3.5) Sync docs beside the exe (CONFIGURATION.md / NOTICE.txt) when shipped with the new binary.
FROM_DIR=$(dirname "$FROM")
TO_DIR=$(dirname "$TO")
for f in CONFIGURATION.md NOTICE.txt; do
  if [ -f "$FROM_DIR/$f" ]; then
    if cp -f "$FROM_DIR/$f" "$TO_DIR/$f" 2>/dev/null; then
      step "updated: $TO_DIR/$f"
    fi
  fi
done

# 4) Start the new version. On failure roll back to the backup and start it.
step "starting new version"
if "$TO" start -c "$CONFIG"; then
  step "status:"
  "$TO" status -c "$CONFIG" | grep -E "后台进程|已运行|running|PID" || true
  "$TO" version || true
  step "done"
  exit 0
fi

step "start failed, rolling back"
if [ -f "$BAK" ]; then
  cp -f "$BAK" "$TO" || fail "rollback copy failed; backup is at $BAK"
  "$TO" start -c "$CONFIG" && step "rolled back to previous version" \
    || fail "rollback start failed; backup is at $BAK"
else
  fail "start failed and no backup exists: $TO"
fi
exit 1
