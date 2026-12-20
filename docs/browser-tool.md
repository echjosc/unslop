# Browser verification tool

`browser.sh` (in `template/.claude/skills/unslop-verify/bin/`) is how agents check pages of the local dev server in a real browser and bring back evidence a reviewer can check. The script finds `unslop` and checks it's recent enough, then hands every argument to `unslop browse` (`cmd/unslop/main.go`, `internal/browse/`), which drives headless Chrome through chromedp over a pipe, with no debugging port.

This file describes the tool as built. The agent-facing reference is `template/.claude/skills/unslop-verify/bin/README.md`; keep the two consistent.

## Commands

```
browser.sh run   --url URL SCENARIO.json   # run a scenario, save evidence
browser.sh show  RUN-ID                    # print a stored run, re-hash its files
browser.sh rerun --url URL RUN-ID          # run a stored run's scenario again, as a new run
```

- `URL` is what `devserver.sh start` prints. Only `http://` on `localhost`, `127.0.0.1` or `[::1]` is accepted, without user info; anything else exits 2.
- Before starting Chrome, `run` and `rerun` check that something answers at the URL, and exit 3 pointing at `devserver.sh start` if nothing does.
- Chrome comes from `UNSLOP_CHROME` or the usual install locations (`/Applications/Google Chrome.app`, Chromium, `google-chrome`, `chromium` on `PATH`). It's never downloaded.
- A run id looks like `20261219-213356-a1b2c3` (UTC time plus 3 random bytes). `show` and `rerun` accept only that shape, so an id can't reach outside the evidence folder.

The script runs the `unslop` that `mise which unslop` names, which is the version the repo's `mise.toml` pins. Without mise, or when mise has no `unslop` for the repo (say the pinned version isn't installed), it uses the one on `PATH` and says so on stderr, with mise's reason and the version it found.

`UNSLOP_BIN` overrides both: set to the path of an `unslop` binary, the script runs that one, for example a dev build (`go build -o .tmp/unslop ./cmd/unslop`, then `UNSLOP_BIN=$PWD/.tmp/unslop`). A path that isn't an executable file exits 3. The `browse show` check still applies (`TestBrowserShRunsUnslopBin`, `TestBrowserShFailsClearlyWhenUnslopBinIsNotExecutable`).

## Exit codes

| Code | `run` / `rerun` | `show` |
|---|---|---|
| 0 | every step and check passed | the run passed and every file matches its hash |
| 1 | a step, check or capture failed (evidence is still written) | the run failed, or a file changed since the run |
| 2 | bad arguments, scenario or URL; for `rerun`, no such run | bad or unknown run id |
| 3 | missing: `unslop` (or one without `browse show`), Chrome, git repo, dev server | not in a git repository |

## Scenario format

One JSON object. Unknown fields are errors, and every error names what to fix. Steps are data: nothing in a scenario runs as a shell command or as page JavaScript. Values reach the page only as JSON-encoded arguments to the tool's own scripts.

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
  ],
  "intercept": [{"method": "POST", "path": "/api/trips", "delay_ms": 1500}],
  "expect_requests": [{"method": "POST", "path": "/api/trips", "count": 1}]
}
```

- **viewports:** `"phone"` is 375x812 at scale 3 with mobile emulation and touch; a number from 200 to 3840 is a desktop width, 800 high. No duplicates.
- **steps,** each with exactly one action:
  - `goto`: a path starting with a single `/`, or a full `http://` URL on the same origin as `--url` (typically a link read into a variable). Any other origin fails the step before Chrome navigates.
  - `fill`: finds an element and replaces its value with `value` (non-empty). Text fields are typed into (Chrome's `Input.insertText`). A `<select>` and a `date`, `time`, `datetime-local`, `month` or `week` input, where typing does nothing, get the value through the element's own `value` setter followed by bubbling `input` and `change` events, the events a user's pick fires, so a framework's handlers see it. Such an input takes the value in its own format (`2027-06-01` for a date, `09:30` for a time); a `<select>` takes an option's value or its text. `<select multiple>` is refused. After 100ms, the step fails unless the field still holds the value: a controlled field whose handler rejected it, or a value in the wrong format, never reports ok.
  - `click`: finds an element and clicks it (taps it at phone width). `clicks` of 2 or 3 clicks again at once without re-finding the element, like a double click.
  - Elements are found by exactly one of `selector` (CSS), `label` (a `<label>`'s text or an `aria-label`) or `text` (the text of a button, link, `[role=button]`, `[role=link]`, submit or button input, or `summary`). The first visible match is used.
  - `wait_for`: a `path` (`*` matches one segment) or `text` on the page.
  - `screenshot`: a full-page PNG called `<name>.png`. Names are letters, digits, `-` and `_`; `final` is taken.
  - `expect`: finds an element (as above, with `selector`, `label` or `text`) and checks at most one thing about it. With nothing else, the element is there (visible). `"absent": true`: no visible element matches. `"attribute": {"name": "aria-invalid", "value": "true"}`: the attribute has exactly that value. `"contains": "Ben (admin)"`: the element's text contains it (whitespace collapsed). `"width"` and/or `"height"` in CSS pixels: the element's box is that size within 1px. It retries until the check passes or the timeout ends, then fails saying what it found: `nothing matches`, `p#members is there and visible`, `input#name has aria-invalid="false", not "true"`, `... has no title attribute`, `p#members shows "Ann (admin)", which doesn't contain "Ben (admin)"`, `button#copy is 120px wide and 40px high, want width 100px (within 1px)`.
  - `read`: finds an element and stores its value in the variable named by `into` (letters, digits, `_`): an input's, textarea's or select's `value`, otherwise its text, or with `"attribute": "href"` that attribute. It waits until the value is non-empty. The step's `note` in run.json and the output shows what was read, like `link = "http://localhost:5173/join/abc"`.
  - **Variables:** `{{name}}` in a `goto`, a `fill` value, a `wait_for` text, or an `expect` `contains` or attribute value is replaced with what an earlier `read` stored, in the same viewport. It's plain text substitution, done once: a value is never run, and `{{...}}` inside a read value isn't replaced again. A name no earlier step reads is a scenario error.
  - Waits default to 10s; `timeout_ms` changes one. A failed step stops that viewport's steps, but the final capture still happens.
- **intercept:** picks requests to the dev server by `path` (`*` matches one segment), with optional `method` and `contains`. `delay_ms` (1 to 60000) holds each matching request; `status` (200 to 599) with an optional `body` answers it without the server. A JSON body is sent as `application/json`, anything else as text. The first matching intercept wins. An intercept that matched nothing fails the run.
- **expect_requests:** same matching, plus `count`. Each viewport must make exactly that many matching requests, counted after in-flight requests finish.
- **contains** is matched against the path and query after URL decoding, and against the decoded text of any path segment or query value that is base64 or base64url printable text (8 characters or more). That's how a TanStack server function (`POST /_serverFn/<base64url JSON id>`) is matched by its export name.

## How a run works

For each viewport, in order:

1. **A Chrome of its own** starts with a fresh temporary profile, which chromedp deletes when that Chrome stops. Nothing (cookies, storage, HTTP cache, favicon fetches) carries over between viewports. Inside it, the viewport runs in a new browser context and tab.
2. The run watches the tab's network (for intercepts, `expect_requests`, the `requests` list and in-flight tracking) and its console (errors and uncaught exceptions).
3. The steps run (see the next section for how they wait).
4. **Final capture:** the final URL, `page.txt` (the body's `innerText`) and `final.png`, whether or not the steps passed.
5. The run waits until no request has been in flight for 300ms (at most 5s), so late responses and the console messages they cause are recorded. It then writes an end marker to the console and reads messages up to it.

**Phone checks** run after every `goto` and `wait_for` and at the end, at phone width only. Each page path must have `<meta name="viewport">` with `width=device-width`, and must not scroll sideways. A sideways-scroll failure names the widest element that sticks out; overflow inside a container that clips or scrolls sideways is allowed. A later failure on the same path replaces a pass.

## Waiting for the page

Server-rendered apps (TanStack Start, Next, Nuxt, Astro islands, SvelteKit and so on) send HTML that works only once their JavaScript takes over. A step that acts earlier hits the bare HTML: a click submits the form natively (a GET to the same page with `?name=...`), and a filled value is reset when the framework renders its own state over it. The tool waits for this by default, without knowing any framework:

- **Ready page,** once per document: after each `goto`, and before a `fill` or `click` when a new document has loaded since the last wait (a native form post or a full reload). Documents are told apart by `performance.timeOrigin`. The page is ready when no request has been in flight for 500ms and a `requestIdleCallback` has run (timeout 2s). Late code is always a request (a code-split chunk, a route module), and running it is main-thread work, so these two signals cover any framework.
- **Ready element,** before every `fill` and `click`: visible; not `:disabled`, `aria-disabled="true"` or (for `fill`) read-only; and in the same place and size on two polls in a row, 100ms apart. For `click` it must also not be covered at its center.
- A page that never goes quiet, like one that holds a long poll open, isn't waited on for more than 10s. The step then runs anyway, with a note on it in run.json and the output, such as "the network didn't go quiet within 10s (1 requests in flight)...".
- Waiting once per document, not before every step, keeps in-flight scenarios possible: a `click` on Cancel while a delayed save is still out runs at once.

## Evidence layout

Evidence goes in `<git common dir>/unslop-evidence/<run-id>/`. That's outside the work tree, so git never shows or commits it, and every worktree shares it, so a reviewer in another worktree finds the run.

```
unslop-evidence/<run-id>/
  run.json
  phone/   page.txt  final.png  <screenshot>.png ...
  1280/    page.txt  final.png  <screenshot>.png ...
```

`run.json` has the run `id`, `url`, `started`/`finished`, `passed`, the `unslop` and `chrome` versions, and `git`: `head`, `dirty`, and the `diff_sha256` of `git diff HEAD` when dirty. It also keeps the `scenario` as given, and `rerun_of` when the run is a rerun. Then, for each viewport: `steps` (`n`, `step`, `ok`, `ms`, plus `status` for a goto, `file` for a screenshot, `note` (also what a `read` stored and the URL a `goto` with a full URL opened), `error`), `checks`, `console`, `requests` (each page load, fetch and XHR to the dev server, with method, path, status, decoded base64 text, failure and what an intercept did), `final_url`, `files` (name to sha256) and `errors`.

The output of `run` lists each step and check, and the sha256 of `page.txt`, `final.png` and each screenshot, as `<viewport>/<file> sha256:<hash>`. `show` prints the same summary from run.json, plus the run's start time, versions and git state. It then hashes every file again; any mismatch or missing file is printed as `CHANGED` and exits 1.

## Safety rules

- Only the local dev server: localhost URLs, `goto` to a path or a URL on the `--url` origin only (checked after variables are substituted), and `intercept`/`expect_requests` that match only requests to that origin.
- Scenarios are data. There is no "eval" step, and the scenario never runs as a command. `browser.sh` is allow-listed in `.claude/settings.json` by prefix, so it passes its arguments to `unslop` as data and never runs them (`internal/install/browser_test.go` tests this).
- Chrome is never downloaded. It uses a temporary profile per viewport, never the user's own.
- Evidence is never written to the work tree. Run ids are validated before they're used as paths.
- Browser tests fail instead of skipping in CI when Chrome is missing, so a green CI means they ran.

## How agents and reviewers use it

- `unslop-verify` skill: any UI change is verified with `browser.sh run`, and the run id and the PNG hashes go into **Verified by**.
- `unslop-reviewer` agent: checks that the report quotes a run id and its PNG hashes, runs `browser.sh show <run-id>`, and checks that every quoted hash appears, that it exits 0, and that the steps exercise the change. It may run `browser.sh rerun` against its own dev server to see it work.

## Phase 3 (this change)

1. A separate Chrome per viewport instead of one Chrome with a browser context per viewport. Before, the favicon was fetched once per Chrome, so only the first viewport logged its 404 (`TestRunGivesEachViewportItsOwnChrome`).
2. The ready-page and ready-element waits above. The fixture `/hydrating` loads its script after the load event, with a 1s delay. Before this change the click submitted the form natively, and the scenario failed with 0 POSTs and 2 page loads; now it passes (`TestRunWaitsForALateHydratingPage`).
3. `show` and `rerun`, with `rerun_of` in run.json (`TestShowAndRerunAStoredRun`, `TestShowRejectsBadRunIDs`).
4. The reviewer agent checks the quoted run id and hashes with `show`.
5. The verify skill requires `browser.sh` for UI changes, with the run id and hashes in the report.

## Fixes from use on tripmates

1. `fill` on a date input reported ok but left the field empty, and the Solid app never saw a value. Date and time inputs and `<select>` are now set with input and change events, and every fill fails unless the field holds the value afterwards (`TestRunFillsDateTimeAndSelectInputsTheFrameworkSees`, `TestRunFailsAFillWhoseValueDoesNotStick`, against the controlled-field fixture `/controlled`).
2. `browser.sh` ran an old `unslop` found on `PATH` instead of the pinned one. It now runs `mise which unslop` (`TestBrowserShRunsTheUnslopMiseTOMLPins`, `TestBrowserShFallsBackToPATHWhenMiseHasNoUnslop`).

## Checking and reading the page (v0.5.0)

On tripmates, agents worked around what scenarios couldn't do: clicking attribute selectors to prove an aria attribute, `curl` to read a join link, `page.txt` to prove something was absent, and screenshot pixels to prove a button kept its size.

1. The `expect` step checks that an element is there, is absent, has an attribute value, contains text, or has a size, and says what it found when it fails (`TestRunPassesEveryKindOfExpect`, `TestRunFailsEachKindOfExpectSayingWhatItFound`, fixture `/invite`).
2. The `read` step stores a field's value, an element's text or an attribute in a variable that later steps use as `{{name}}` (`TestRunReadsValuesIntoVariablesForLaterSteps`). `goto` takes a full URL only on the `--url` origin (`TestRunRefusesAGotoToAnotherOrigin`, `TestGotoURLStaysOnTheDevServer`).
