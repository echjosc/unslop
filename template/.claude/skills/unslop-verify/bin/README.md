# Verification tools

Reproducible tools agents use to check their work like a user would. Agents use these instead of writing throwaway scripts, which drift.

## Tools

- `devserver.sh`: the one way to run the dev server during verification. `start` runs `just dev` in the background, waits until the server answers and prints its URL; `url` prints it again; `stop` stops every process it started and confirms the port is free. Its record and the server's log are in `.git/unslop-devserver/`. Run `devserver.sh --help` for details.
- `browser.sh`: the one way to check pages in a browser. `run --url <URL from devserver.sh> <scenario.json>` opens each viewport in headless Chrome, runs the steps, and saves the evidence (see below). `show <run-id>` prints a stored run's summary, steps, checks and file hashes, and hashes the files again: one that changed since the run is marked `CHANGED`. `rerun --url <URL> <run-id>` runs a stored run's scenario again as a new run, whose run.json records `rerun_of`. Exit codes: 0 passed, 1 a step or check failed (for `show`: the run failed or a file changed), 2 bad arguments, scenario or run id, 3 something it needs is missing. It runs the `unslop` pinned in `mise.toml` (falling back, with a message, to the one on `PATH` when mise can't provide it; set `UNSLOP_BIN` to an unslop binary's path to run that one instead, such as a dev build you're testing) and Chrome or Chromium installed (or `UNSLOP_CHROME` set to one); it never downloads a browser.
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

- **Viewports:** `"phone"` is 375x812 with mobile emulation and touch; a number is a desktop width (800 high). Each viewport runs every step in a Chrome of its own, with a new profile, so nothing (cookies, caches, favicon fetches) carries over between viewports.
- **Steps:** each has one action. `goto` takes a path on the dev server, or a full URL only on the same origin as `--url` (like a link you read, see below). `fill` and `click` find an element by exactly one of `selector` (CSS), `label` (a `<label>`'s text or an `aria-label`) or `text` (a button's or link's text); `fill` replaces the field's value: give a date, time, month or week input its own format (`2027-06-01`, `09:30`, `2027-06`, `2027-W22`), and a `<select>` an option's value or text. A fill fails if the field doesn't hold the value afterwards, for example because the page rejected it. `click` takes `"clicks": 2` (or 3) to click again at once, like a user double-clicking: it doesn't wait for the element again, so a button that disabled itself ignores the extra click. `wait_for` takes a `path` (`*` matches one segment) or `text`. `screenshot` saves `<name>.png`. Waits default to 10s; set `timeout_ms` to change one. A failed step stops that viewport.
- **Checking the page:** `expect` finds an element the same way and checks one thing, retrying until it passes or times out. Use it instead of clicking a selector, reading `page.txt` or measuring screenshots:
  - `{"expect": {"label": "Your name"}}`: it's there and visible.
  - `{"expect": {"selector": "form#join", "absent": true}}`: nothing visible matches.
  - `{"expect": {"label": "Your name", "attribute": {"name": "aria-invalid", "value": "true"}}}`: the attribute has exactly that value.
  - `{"expect": {"selector": "main", "contains": "Ben (admin)"}}`: its text contains that.
  - `{"expect": {"text": "Copy link", "width": 96, "height": 36}}`: its size in CSS pixels, within 1px (give either or both).

  A failure says what it found instead, for example `input#name has aria-invalid="false", not "true"` or `button#copy is 120px wide and 40px high, want width 100px (within 1px)`. To learn a size, expect a wrong one once and read the error. After a click that navigates, `wait_for` the new path before an `absent` check, or it can pass on the old page. After a click that changes the page in place, first `expect` the new state (the text or attribute the click should produce), then measure: a size or attribute check run straight after the click can pass or fail on the page as it was before the click.
- **Reading values:** `{"read": {"label": "Join link", "into": "link"}}` stores an input's value (or, for other elements, its text; with `"attribute": "href"`, that attribute) once it's non-empty. Later steps use it as `{{link}}` in `goto`, `fill` values, `wait_for` text and `expect` text or attribute values: `{"goto": "{{link}}"}`. It's plain text substitution, never run. Variables are per viewport, and the step's note in the output shows what was read. Never `curl` a page to get a value.
- **Waiting for the page:** server-rendered pages work only once their JavaScript takes over (hydrates); act earlier and a click submits a form natively, or a filled value is reset. So after each `goto`, and before the first `fill` or `click` on any newly loaded page, the run waits until no request has been in flight for 500ms and the page's main thread is idle. Before every `fill` and `click`, the element must also be enabled (not `disabled`, `aria-disabled` or, for `fill`, read-only) and stay in the same place for two polls in a row. None of this knows a framework, so you don't need to add waits for hydration. A page that never goes quiet (a long poll) gets a note on the step after 10s, and the step runs anyway. Waiting happens once per page load, so a `click` while a request is still out (a Cancel button during a slow save) still runs at once.
- **Checks at phone width,** after every `goto` and `wait_for` and at the end: the page has `<meta name="viewport" content="width=device-width, ...">`, and it doesn't scroll sideways. A sideways-scroll failure names the widest element that sticks out.
- **Requests:** `intercept` and `expect_requests` pick requests to the dev server by `path` (`*` matches one segment), and optionally `method` and `contains`. `contains` is text the path or query must hold after URL decoding; path segments and query values that are base64 or base64url text are decoded too, so it can find a function name inside an RPC framework's encoded URL.
  - `intercept` changes matching requests in every viewport: `delay_ms` holds each one that long (up to 60000) before it goes to the server, and `status` with an optional `body` answers it without the server (JSON bodies are sent as `application/json`, others as text). Give either or both. The first intercept that matches a request handles it. An intercept that matches nothing fails the run, because the scenario then tests nothing.
  - `expect_requests` fails the run unless exactly `count` matching requests were made at each viewport, counted after the requests still in flight finish.
  - To find the match for a request, run the scenario once without it and read `"requests"` in run.json: every page load, fetch and XHR to the dev server, with its method, path, status, and `decoded`, the text of the base64 parts of its URL. Pick the path pattern and a word from `decoded` (like the function's name) for `contains`.

  ```json
  {
    "viewports": ["phone", 1280],
    "steps": [
      {"goto": "/trips/new"},
      {"click": {"text": "Create trip", "clicks": 2}},
      {"wait_for": {"text": "Trip created"}}
    ],
    "intercept": [{"method": "POST", "path": "/api/trips", "delay_ms": 1500}],
    "expect_requests": [{"method": "POST", "path": "/api/trips", "count": 1}]
  }
  ```

  That checks a slow save can't be submitted twice. To see the error state, answer instead: `{"path": "/api/trips", "status": 500, "body": "{\"error\": \"down\"}"}`, then `wait_for` the error text.
- **Evidence** goes in `unslop-evidence/<run-id>/` in the git dir (`git rev-parse --git-common-dir`), shared by every worktree and never committed. Each viewport has a folder with `page.txt`, `final.png` and your screenshots; `run.json` holds the scenario, the git commit and whether the tree was dirty, the Chrome version, each step and check, the requests, console errors and uncaught exceptions (including those that arrive while the last requests finish), and a sha256 for every file. The tool prints the run id, the folder and the hashes: put the run id and the PNG hashes in your report. A reviewer runs `browser.sh show <run-id>` and compares.

## Adding tools

Add a tool here when you notice agents improvising the same verification twice. Good first tools:

- `call`: hit an endpoint with a saved request and print status, headers and body
- `trace`: run a scenario and capture a performance trace or timing numbers

Each tool should:

- run from the repo root with clear arguments and a `--help`
- print evidence a reviewer can read (paths to screenshots, response bodies, numbers)
- exit non-zero when it can't do its job

Treat these as infrastructure: when one breaks, fixing it is real work.
