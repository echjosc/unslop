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
#
# It runs the unslop mise.toml pins. Set UNSLOP_BIN to the path of another
# unslop binary to run that one instead, for example a dev build under test.
set -euo pipefail

usage() { sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//'; }
missing() { echo "browser: $*" >&2; exit 3; }

case "${1:-}" in
  -h | --help | help) usage; exit 0 ;;
  "") usage >&2; exit 2 ;;
esac

# The browser is driven by 'unslop browse', which reads these arguments as data.
# Use the unslop mise.toml pins: an older one on PATH may lack what the
# scenario needs. Without mise, or without the pinned version installed, fall
# back to PATH and say so. UNSLOP_BIN overrides both.
if [ -n "${UNSLOP_BIN:-}" ]; then
  [ -x "$UNSLOP_BIN" ] && [ ! -d "$UNSLOP_BIN" ] \
    || missing "UNSLOP_BIN is set to $UNSLOP_BIN, which isn't an executable file. Point it at an unslop binary, or unset it to use the one mise.toml pins."
  unslop=$UNSLOP_BIN
  reason=""
elif ! command -v mise > /dev/null; then
  reason="mise isn't installed"
elif ! mise_error=$(mise which unslop 2>&1 > /dev/null); then
  reason="mise has no unslop for this repo (${mise_error%%$'\n'*})"
else
  unslop=$(mise which unslop)
  reason=""
fi
if [ -n "$reason" ]; then
  unslop=$(command -v unslop) \
    || missing "unslop isn't on PATH and $reason; it drives the browser for this script. Run 'just setup' (mise.toml pins it), or install it: mise use github:echjosc/unslop"
  echo "browser: $reason, so using $unslop from PATH ($("$unslop" version)), which may not be the version mise.toml pins. Run 'just setup' to install the pinned one." >&2
fi
"$unslop" browse show --help > /dev/null 2>&1 \
  || missing "$("$unslop" version) has no 'browse show' command ($unslop). Update the unslop version in mise.toml, then run 'just setup'."
exec "$unslop" browse "$@"
