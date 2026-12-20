#!/usr/bin/env bash
# Make and delete scratch folders for verification.
#
#   scratch.sh new <name>       create the scratch folder <name> and print its path
#   scratch.sh clean <name>     delete it
#   scratch.sh clean --all      delete every scratch folder
#
# <name> is letters, digits, - and _, starting with a letter or digit.
#
# Scratch folders live in .tmp/scratch/ at the root of the checkout (each
# worktree has its own). `new` adds that folder to the repo's info/exclude,
# so git never shows it, without touching .gitignore. Nothing outside it can
# be deleted.
set -euo pipefail

usage() { sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'; }
die() { echo "scratch: $*" >&2; exit 1; }

root=$(git rev-parse --show-toplevel 2>/dev/null) \
  || die "$PWD is not inside a git repository. Run this from the project (it keeps scratch folders out of git with the repo's info/exclude)."
base="$root/.tmp/scratch"
self=".claude/skills/unslop-verify/bin/scratch.sh"

# check_name NAME exits with the reason if NAME isn't a plain folder name.
check_name() {
  case "$1" in
    "") die "a name is required (see --help)" ;;
    */*) die "'$1' contains '/'; use a plain name like 'api-check'" ;;
    *..*) die "'$1' contains '..'; use a plain name like 'api-check'" ;;
    -*) die "'$1' starts with '-'; start with a letter or digit" ;;
  esac
  [[ $1 =~ ^[A-Za-z0-9_-]+$ ]] || die "'$1' has characters other than letters, digits, - and _"
}

# exclude_from_git adds the scratch folder to info/exclude, which every
# worktree of the repo shares, unless it's already there.
exclude_from_git() {
  local exclude
  exclude=$(git rev-parse --git-path info/exclude)
  if [ -f "$exclude" ] && grep -qxF "/.tmp/scratch/" "$exclude"; then
    return 0
  fi
  mkdir -p "$(dirname "$exclude")"
  echo "/.tmp/scratch/" >> "$exclude"
}

cmd_new() {
  [ $# -eq 1 ] || die "usage: $self new <name>"
  check_name "$1"
  local dir="${base:?}/${1:?}"
  [ ! -e "$dir" ] || die "$1 already exists at $dir. Use it, or delete it first: $self clean $1"
  exclude_from_git
  mkdir -p "$dir"
  echo "$dir"
}

cmd_clean() {
  [ $# -eq 1 ] || die "usage: $self clean <name> | --all"
  if [ "$1" = "--all" ]; then
    rm -rf "${base:?}"
    echo "scratch: deleted every scratch folder."
    return 0
  fi
  check_name "$1"
  local dir="${base:?}/${1:?}"
  if [ ! -e "$dir" ] && [ ! -L "$dir" ]; then
    echo "scratch: no scratch folder named $1, nothing to delete."
    return 0
  fi
  rm -rf "${dir:?}"
  echo "scratch: deleted $1."
}

case "${1:-}" in
  new) shift; cmd_new "$@" ;;
  clean) shift; cmd_clean "$@" ;;
  -h | --help | help) usage ;;
  *) usage >&2; exit 2 ;;
esac
