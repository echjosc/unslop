# Verification tools

Reproducible tools agents use to check their work like a user would. Agents use these instead of writing throwaway scripts, which drift.

## Tools

- `devserver.sh`: the one way to run the dev server during verification. `start` runs `just dev` in the background, waits until the server answers and prints its URL; `url` prints it again; `stop` stops every process it started and confirms the port is free. Its record and the server's log are in `.git/unslop-devserver/`. Run `devserver.sh --help` for details.
- `browser.sh`: the one way to check pages in a browser. `run --url <URL from devserver.sh> <scenario.json>` opens each viewport in headless Chrome, runs the steps, and saves the evidence (see below). Exit codes: 0 passed, 1 a step or check failed, 2 bad arguments or scenario, 3 something it needs is missing. It needs `unslop` (pinned in `mise.toml`) and Chrome or Chromium installed (or `UNSLOP_CHROME` set to one); it never downloads a browser.
- `scratch.sh`: the one way to make and delete scratch files. `new <name>` creates `.tmp/scratch/<name>/` and prints its path; `clean <name>` or `clean --all` deletes. `new` lists `.tmp/scratch/` in the repo's `info/exclude`, so git never shows it and `.gitignore` stays untouched. Names are plain (letters, digits, `-`, `_`), so nothing outside can be deleted. Don't use it, `rm` or anything else on Claude Code's own scratchpad files.

Run them from the repo root by their relative path (`.claude/skills/unslop-verify/bin/<tool>`): that's the form `.claude/settings.json` allows without a permission prompt. Run commands in other folders in a subshell, `( cd <dir> && <command> )`, so you stay at the root.

## browser.sh scenarios

Write the scenario into a scratch folder (`scratch.sh new <name>`). It's JSON, and its steps are data: nothing in it runs as a command or as page JavaScript.

```json
{
  "viewports": ["phone", 1280],
  "steps": [
    {"goto": "/trips/new"},
    {"fill": {"label": "Trip name", "value": "Lisbon"}},
    {"click": {"text": "Create trip"}},
    {"wait_for": {"path": "/trips/*"}},
    {"wait_for": {"text": "Lisbon", "timeout_ms": 5000}},
    {"screenshot": "created"}
  ]
}
```

- **Viewports:** `"phone"` is 375x812 with mobile emulation and touch; a number is a desktop width (800 high). Each viewport runs every step in a fresh browser context.
- **Steps:** each has one action. `goto` takes a path on the dev server, never a full URL. `fill` and `click` find an element by exactly one of `selector` (CSS), `label` (a `<label>`'s text or an `aria-label`) or `text` (a button's or link's text); `fill` replaces the field's value. `wait_for` takes a `path` (`*` matches one segment) or `text`. `screenshot` saves `<name>.png`. Waits default to 10s; set `timeout_ms` to change one. A failed step stops that viewport.
- **Checks at phone width,** after every `goto` and `wait_for` and at the end: the page has `<meta name="viewport" content="width=device-width, ...">`, and it doesn't scroll sideways. A sideways-scroll failure names the widest element that sticks out.
- **Evidence** goes in `unslop-evidence/<run-id>/` in the git dir (`git rev-parse --git-common-dir`), shared by every worktree and never committed. Each viewport has a folder with `page.txt`, `final.png` and your screenshots; `run.json` holds the scenario, the git commit and whether the tree was dirty, the Chrome version, each step and check, console errors and uncaught exceptions, and a sha256 for every file. The tool prints the folder and the hashes: put them in your report.

## Adding tools

Add a tool here when you notice agents improvising the same verification twice. Good first tools:

- `call`: hit an endpoint with a saved request and print status, headers and body
- `trace`: run a scenario and capture a performance trace or timing numbers

Each tool should:

- run from the repo root with clear arguments and a `--help`
- print evidence a reviewer can read (paths to screenshots, response bodies, numbers)
- exit non-zero when it can't do its job

Treat these as infrastructure: when one breaks, fixing it is real work.
