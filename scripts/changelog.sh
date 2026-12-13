#!/usr/bin/env bash
set -euo pipefail

since="$(git describe --tags --abbrev=0 2>/dev/null || true)"
range="${since:+$since..}HEAD"

declare -A titles=(
  [feat]="Features" [fix]="Fixes" [perf]="Performance" [refactor]="Refactoring"
  [docs]="Documentation" [test]="Tests" [build]="Build" [chore]="Chores"
)
order=(feat fix perf refactor docs test build chore)

log="$(git log --no-merges --format='%s' "$range")"
for t in "${order[@]}"; do
  lines="$(printf '%s\n' "$log" | grep -E "^$t(\([^)]*\))?!?: " || true)"
  [ -z "$lines" ] && continue
  printf '### %s\n\n' "${titles[$t]}"
  printf '%s\n' "$lines" | sed -E "s/^$t(\(([^)]*)\))?!?: /- \2\x01 /" | sed -E 's/^- \x01 /- /; s/^- ([^\x01]+)\x01 /- **\1**: /'
  printf '\n'
done
