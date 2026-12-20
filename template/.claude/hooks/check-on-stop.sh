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

# A dev server left running from verification keeps its port busy. Warn, don't block.
devserver=".claude/skills/unslop-verify/bin/devserver.sh"
if [ -x "$devserver" ] && url=$("$devserver" url 2>/dev/null); then
  echo "unslop: a dev server is still running at $url. Stop it when you're done: $devserver stop" >&2
fi

# Secrets never belong in git. Warn, don't block: the agent can't untrack files
# or rotate secrets, and CI fails on them.
secrets=$(git -c core.quotePath=false ls-files -- ':(glob)**/.env' ':(glob)**/.env.*' ':(glob)**/.dev.vars*' 2>/dev/null)
if [ -n "$secrets" ]; then
  {
    echo "unslop: git tracks files that hold secrets, and CI will fail until they're gone:"
    printf '%s\n' "$secrets"
    echo "Tell the human: remove them from git (git rm --cached <file>), list them in .gitignore and rotate every secret they held. If one is an example file, rename it to env.example (or example.dev.vars). Don't read or print them."
  } >&2
fi

# Every changed path: unstaged, staged and untracked. --no-renames lists both
# sides of a rename, so moving code into docs/ still counts as a code change.
changed=$({
  git -c core.quotePath=false diff --name-only --no-renames
  git -c core.quotePath=false diff --cached --name-only --no-renames
  git -c core.quotePath=false ls-files --others --exclude-standard
} 2>/dev/null)

# Nothing changed means nothing to check.
if [ -z "$changed" ]; then
  rm -f "$count_file"
  exit 0
fi

# Docs and specs can't break the checks, and a failure unrelated to them would
# only burn retries on spec and plan work.
docs_only=1
while IFS= read -r path; do
  case "$path" in
    specs/* | .specify/* | docs/* | *.md) ;;
    *) docs_only=0 ;;
  esac
done <<< "$changed"
if [ "$docs_only" = 1 ]; then
  rm -f "$count_file"
  echo "unslop: only docs and specs changed, so the Stop hook skipped check-fast." >&2
  exit 0
fi

# A fresh project has no checks yet: check-fast is still the unslop placeholder.
# Blocking then would only burn retries on spec and plan work, so let the agent
# stop. CI's `just check` keeps failing loudly until the recipes are implemented.
# check-fast usually only depends on unslop's _unslop-check-fast, so follow its
# dependencies: it's a placeholder if any recipe it runs uses _todo.
placeholder=$(just --dump --dump-format json 2>/dev/null | jq -r '
  .recipes as $all
  | [ "check-fast" | recurse($all[.].dependencies[]?.recipe) ]
  | any(.[]; . == "_todo" or ($all[.].body | tostring | contains("_todo")))
' 2>/dev/null || true)
if [ "$placeholder" = true ]; then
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
