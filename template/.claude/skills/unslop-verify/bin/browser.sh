#!/usr/bin/env bash
# Check pages of the running dev server in headless Chrome, and keep the evidence.
#
#   browser.sh run --url URL SCENARIO.json
#
# URL is what devserver.sh start prints. SCENARIO.json lists the viewports and the
# steps (see README.md next to this script). Evidence goes in the git dir, in
# unslop-evidence/<run-id>/: run.json, page.txt and screenshots for each viewport.
#
# Exit codes: 0 passed, 1 a step or check failed, 2 bad arguments or scenario,
# 3 something it needs is missing (unslop, Chrome, the dev server).
set -euo pipefail

usage() { sed -n '2,11p' "$0" | sed 's/^# \{0,1\}//'; }
missing() { echo "browser: $*" >&2; exit 3; }

case "${1:-}" in
  -h | --help | help) usage; exit 0 ;;
  "") usage >&2; exit 2 ;;
esac

# The browser is driven by 'unslop browse', which reads these arguments as data.
command -v unslop > /dev/null \
  || missing "unslop isn't on PATH; it drives the browser for this script. Run 'just setup' (mise.toml pins it), or install it: mise use github:echjosc/unslop"
unslop browse --help > /dev/null 2>&1 \
  || missing "$(unslop version) has no 'browse' command. Update the unslop version in mise.toml, then run 'just setup'."
exec unslop browse "$@"
