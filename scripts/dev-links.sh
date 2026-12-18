#!/usr/bin/env bash
# Point .claude/ at unslop's own harness so this repo runs on what it ships.
#
#   dev-links.sh           create or refresh .claude/
#   dev-links.sh --check   fail if .claude/ has drifted from template/.claude/
#
# .claude/ is a real folder (gitignored), not a link to template/.claude, because
# Spec Kit installs its own skills into .claude/skills/ and those must never land
# in template/. Inside it:
#   - hooks/, agents/ and each unslop skill are links into template/.claude/
#   - settings.json is a copy: Spec Kit refuses to open it through a link.
#     `just setup` refreshes the copy, and --check fails if it differs.
set -euo pipefail
cd "$(dirname "$0")/.."

links=(hooks agents)
for skill in template/.claude/skills/*/; do
  links+=("skills/$(basename "$skill")")
done

if [ "${1:-}" = "--check" ]; then
  bad=0
  fail() { echo "dev-links: $*" >&2; bad=1; }
  if [ -L .claude ]; then
    fail ".claude must be a folder, not a link (run: just setup)"
    exit 1
  fi
  [ -d .claude ] || exit 0   # not set up yet; nothing to check
  for item in "${links[@]}"; do
    if [ -e ".claude/$item" ] && [ ! -L ".claude/$item" ]; then
      fail ".claude/$item is a copy; edit template/.claude/$item instead (run: just setup)"
    fi
  done
  if [ -e .claude/settings.json ] && ! cmp -s template/.claude/settings.json .claude/settings.json; then
    fail ".claude/settings.json differs from template/.claude/settings.json; edit the template, then run: just setup"
  fi
  exit "$bad"
fi

[ -L .claude ] && rm .claude   # replace the whole-folder link from earlier versions
mkdir -p .claude/skills

for item in "${links[@]}"; do
  case "$item" in
    skills/*) target="../../template/.claude/$item" ;;
    *) target="../template/.claude/$item" ;;
  esac
  ln -sfn "$target" ".claude/$item"
done

rm -f .claude/settings.json
cp template/.claude/settings.json .claude/settings.json

echo "dev-links: .claude/ is set up from template/.claude/"
