#!/usr/bin/env bash
# Generate install-assets/legacy/: the harness files unslop v0.1.0 to v0.3.0
# installed, so `unslop update` can migrate repos those releases set up (see
# docs/update.md, "Legacy repos"). The set of releases is closed: this ran once
# and its output is committed. Rerunning it must produce no git diff.
#
#   files/<blob>   each distinct file, named by its git blob hash
#   index.tsv      release, stack ("-" for none), path as installed, blob
#
# Each stack's rows list what init installed with that stack: the template
# files, each replaced by the stack's file at the same path. Every row set
# includes the constitution at the path Spec Kit keeps it.
set -euo pipefail
cd "$(dirname "$0")/.."

releases="v0.1.0 v0.1.1 v0.1.2 v0.2.0 v0.3.0"
out=install-assets/legacy
constitution=.specify/memory/constitution.md

rm -rf "$out"
mkdir -p "$out/files"
: > "$out/index.tsv"

emit() { # release stack path blob
  printf '%s\t%s\t%s\t%s\n' "$1" "$2" "$3" "$4" >> "$out/index.tsv"
  if [ ! -e "$out/files/$4" ]; then
    git cat-file blob "$4" > "$out/files/$4"
  fi
}

for release in $releases; do
  stacks="-"
  for dir in $(git ls-tree -d --name-only "$release" stacks/); do
    stacks="$stacks ${dir#stacks/}"
  done
  for stack in $stacks; do
    stack_paths=""
    if [ "$stack" != "-" ]; then
      while IFS=$'\t' read -r meta path; do
        rel=${path#"stacks/$stack/"}
        emit "$release" "$stack" "$rel" "${meta##* }"
        stack_paths="$stack_paths$rel"$'\n'
      done < <(git ls-tree -r "$release" "stacks/$stack/")
    fi
    while IFS=$'\t' read -r meta path; do
      rel=${path#template/}
      if grep -qxF "$rel" <<< "$stack_paths"; then
        continue
      fi
      emit "$release" "$stack" "$rel" "${meta##* }"
    done < <(git ls-tree -r "$release" template/)
    emit "$release" "$stack" "$constitution" "$(git rev-parse "$release:install-assets/constitution.md")"
  done
done
