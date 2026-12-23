#!/usr/bin/env sh
# Bump the patch component of VERSION (v0.8.22 -> v0.8.23) and keep
# wails.json info.productVersion in sync.
#
# Usage:
#   sh scripts/bump-version.sh [--dry-run]
#
# All messages stay ASCII so Git Bash / cmd consoles print cleanly.
set -u

DRY=0
while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1; shift ;;
    -h|--help)
      sed -n '2,8p' "$0" | sed 's/^# \{0,1\}//'
      exit 0 ;;
    *) echo "[error] unknown argument: $1" >&2; exit 2 ;;
  esac
done

fail() { echo "[error] $*" >&2; exit 1; }

ROOT=$(cd "$(dirname "$0")/.." && pwd)
VF="$ROOT/VERSION"
WF="$ROOT/wails.json"

[ -f "$VF" ] || fail "VERSION file not found: $VF"

raw=$(tr -d ' \t\r\n' < "$VF")
[ -n "$raw" ] || fail "VERSION file is empty: $VF"

case "$raw" in
  v*) prefix="v"; num=${raw#v} ;;
  *)  prefix="";  num="$raw" ;;
esac

major=${num%%.*}
rest=${num#*.}
[ "$rest" != "$num" ] || fail "VERSION must be MAJOR.MINOR.PATCH: $raw"
minor=${rest%%.*}
patch=${rest#*.}
[ "$patch" != "$rest" ] || patch=0

case "$major" in ''|*[!0-9]*) fail "VERSION must be numeric: $raw" ;; esac
case "$minor" in ''|*[!0-9]*) fail "VERSION must be numeric: $raw" ;; esac
case "$patch" in ''|*[!0-9]*) fail "VERSION must be numeric: $raw" ;; esac

new="$prefix$major.$minor.$((patch + 1))"

if [ "$DRY" = "1" ]; then
  echo "[version] dry run: $raw -> $new"
  exit 0
fi

printf '%s\n' "$new" > "$VF" || fail "failed to write $VF"

if [ -f "$WF" ]; then
  tmp="$WF.tmp.$$"
  sed "s/\"productVersion\"[[:space:]]*:[[:space:]]*\"[^\"]*\"/\"productVersion\": \"$major.$minor.$((patch + 1))\"/" "$WF" > "$tmp" \
    && mv -f "$tmp" "$WF" \
    || { rm -f "$tmp"; fail "failed to update $WF"; }
fi

echo "[version] $raw -> $new"
