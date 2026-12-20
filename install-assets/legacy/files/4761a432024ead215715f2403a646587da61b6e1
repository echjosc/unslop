#!/usr/bin/env bash
# Check pages of the running dev server in headless Chrome, and keep the evidence.
#
#   browser.sh run --url URL SCENARIO.json
#   browser.sh show RUN-ID
#   browser.sh rerun --url URL RUN-ID
#
# URL is what devserver.sh start prints. SCENARIO.json lists the viewports and the
# steps (see README.md next to this script). Evidence goes in the git dir, in
# unslop-evidence/<run-id>/: run.json, page.txt and screenshots for each viewport.
# show prints a stored run and checks its files still match their hashes; rerun
# runs a stored run's scenario again as a new run.
#
# Exit codes: 0 passed, 1 a step or check failed (for show: or a file changed),
# 2 bad arguments, scenario or run id, 3 something it needs is missing (unslop,
# Chrome, the dev server).
set -euo pipefail

usage() { sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'; }
missing() { echo "browser: $*" >&2; exit 3; }

case "${1:-}" in
  -h | --help | help) usage; exit 0 ;;
  "") usage >&2; exit 2 ;;
esac

# The browser is driven by 'unslop browse', which reads these arguments as data.
command -v unslop > /dev/null \
  || missing "unslop isn't on PATH; it drives the browser for this script. Run 'just setup' (mise.toml pins it), or install it: mise use github:echjosc/unslop"
unslop browse show --help > /dev/null 2>&1 \
  || missing "$(unslop version) has no 'browse show' command. Update the unslop version in mise.toml, then run 'just setup'."
exec unslop browse "$@"
