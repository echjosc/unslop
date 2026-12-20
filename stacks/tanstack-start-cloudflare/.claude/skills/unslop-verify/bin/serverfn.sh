#!/usr/bin/env bash
# Call a TanStack Start server function on the running dev server, the way the
# app's client does, and print the status and the decoded result or error.
#
#   serverfn.sh --url URL NAME [INPUT-JSON]
#
# URL is what devserver.sh start prints (local http only). NAME is the export in
# 'export const NAME = createServerFn(...)' under src/; INPUT-JSON is its data.
# It encodes the input and decodes the reply with the seroval the app's own
# TanStack Start packages use (from node_modules), so run 'just setup' first.
#
# Exit codes: 0 a result, 1 the function threw or the call was refused (even
# when the HTTP status is 200), 2 bad arguments or no such function,
# 3 something it needs is missing (node, the app's packages, the dev server).
set -euo pipefail

usage() { sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'; }
missing() { echo "serverfn: $*" >&2; exit 3; }

case "${1:-}" in
  -h | --help | help) usage; exit 0 ;;
  "") usage >&2; exit 2 ;;
esac

bin=$(cd "$(dirname "$0")" && pwd)
root=$(git rev-parse --show-toplevel 2>/dev/null) \
  || missing "$PWD is not inside a git repository. Run this from the app's root."
command -v node > /dev/null \
  || missing "node isn't on PATH. Run 'just setup' (mise.toml pins it)."
cd "$root"
# The arguments go to node as data; serverfn.mjs never runs them.
exec node --experimental-import-meta-resolve "$bin/serverfn.mjs" "$@"
