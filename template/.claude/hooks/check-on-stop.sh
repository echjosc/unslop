#!/usr/bin/env bash
# unslop Stop hook: an agent can't finish while `just check-fast` fails.
#
# Exit 2 blocks the stop and sends the errors back to the agent so it fixes them.
# After 3 failed attempts in one session it lets the agent stop anyway, so it can
# never loop forever. AGENTS.md then requires the agent to report the failure.
set -uo pipefail

input=$(cat)
session=$(printf '%s' "$input" | jq -r '.session_id // "unknown"' 2>/dev/null || echo unknown)
count_file="${TMPDIR:-/tmp}/unslop-stop-${session}"

cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

# Nothing changed means nothing to check.
if git diff --quiet 2>/dev/null && git diff --cached --quiet 2>/dev/null \
  && [ -z "$(git ls-files --others --exclude-standard 2>/dev/null)" ]; then
  rm -f "$count_file"
  exit 0
fi

# A fresh project has no checks yet: check-fast is still the unslop placeholder.
# Blocking then would only burn retries on spec and plan work, so let the agent
# stop. CI's `just check` keeps failing loudly until the recipes are implemented.
recipe=$(just --show check-fast 2>/dev/null || true)
if [[ "$recipe" == *_todo* ]]; then
  rm -f "$count_file"
  echo "unslop: check-fast isn't implemented yet, so the Stop hook skipped it." >&2
  exit 0
fi

if out=$(just check-fast 2>&1); then
  rm -f "$count_file"
  exit 0
fi

attempts=$(cat "$count_file" 2>/dev/null || echo 0)
if [ "$attempts" -ge 3 ]; then
  rm -f "$count_file"
  exit 0
fi
echo $((attempts + 1)) > "$count_file"

{
  echo "just check-fast failed (attempt $((attempts + 1)) of 3). Fix the cause before finishing."
  echo "Don't weaken the check, edit its config, or add ignore comments."
  echo
  printf '%s\n' "$out" | tail -60
} >&2
exit 2
