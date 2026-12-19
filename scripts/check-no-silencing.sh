#!/usr/bin/env bash
# Fail if any file silences a check: a shellcheck disable directive or a
# nolint comment. Fixing the cause is the only way past a check here.
#
# It matches the directive forms (shellcheck disable=..., //nolint followed by
# ":", a space or the end of the line), so docs can still name them.
set -euo pipefail
cd "$(dirname "$0")/.."

self="scripts/check-no-silencing.sh"
pattern='shellcheck[[:space:]]+disable=|//nolint([:[:space:]]|$)'

status=0
matches=$(grep -rnIE --exclude-dir=.git --exclude-dir=.tmp --exclude-dir=dist "$pattern" .) || status=$?
if [ "$status" -gt 1 ]; then
  echo "check-no-silencing: grep failed (exit $status)" >&2
  exit "$status"
fi

found=0
while IFS= read -r match; do
  [ -n "$match" ] || continue
  match=${match#./}
  file=${match%%:*}
  rest=${match#*:}
  line=${rest%%:*}
  [ "$file" = "$self" ] && continue
  echo "$file:$line: silences a check (${rest#*:}). Fix the cause; don't silence the check." >&2
  found=1
done <<< "$matches"
exit "$found"
