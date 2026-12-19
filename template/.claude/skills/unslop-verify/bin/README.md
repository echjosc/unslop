# Verification tools

Reproducible tools agents use to check their work like a user would. Agents use these instead of writing throwaway scripts, which drift.

## Tools

- `devserver.sh`: the one way to run the dev server during verification. `start` runs `just dev` in the background, waits until the server answers and prints its URL; `url` prints it again; `stop` stops every process it started and confirms the port is free. Its record and the server's log are in `.git/unslop-devserver/`. Run `devserver.sh --help` for details.
- `scratch.sh`: the one way to make and delete scratch files. `new <name>` creates `.tmp/scratch/<name>/` and prints its path; `clean <name>` or `clean --all` deletes. `new` lists `.tmp/scratch/` in the repo's `info/exclude`, so git never shows it and `.gitignore` stays untouched. Names are plain (letters, digits, `-`, `_`), so nothing outside can be deleted. Don't use it, `rm` or anything else on Claude Code's own scratchpad files.

Run both from the repo root by their relative path (`.claude/skills/unslop-verify/bin/<tool>`): that's the form `.claude/settings.json` allows without a permission prompt. Run commands in other folders in a subshell, `( cd <dir> && <command> )`, so you stay at the root.

## Adding tools

Add a tool here when you notice agents improvising the same verification twice. Good first tools:

- `screenshot`: open a URL at given widths and save screenshots (for example with Playwright)
- `call`: hit an endpoint with a saved request and print status, headers and body
- `trace`: run a scenario and capture a performance trace or timing numbers

Each tool should:

- run from the repo root with clear arguments and a `--help`
- print evidence a reviewer can read (paths to screenshots, response bodies, numbers)
- exit non-zero when it can't do its job

Treat these as infrastructure: when one breaks, fixing it is real work.
