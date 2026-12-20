# browser.sh can check and read the page

## Task

v0.5.0 batch, task 2: `expect` and `read` steps for `browser.sh`, `{{name}}` variables in later steps, `goto` to a full URL only on the `--url` origin. Also: the save-reports rule in this repo's `AGENTS.md`.

## Changed

- **CLI (`internal/browse/`)**
  - `scenario.go`: `Expect` (there by default, or `absent`, `attribute` {name, value}, `contains`, `width`/`height` within 1px) and `Read` (`into`, optional `attribute`) steps. `{{name}}` is checked at parse time: every name must be read by an earlier step. `Step.substitute` replaces names in `goto`, `fill` values, `wait_for` text and `expect` text/attribute values, in one pass. `gotoURL` accepts a path, or a full URL whose `scheme://host` equals the `--url` origin; anything else (another host or port, https, user info, `//host`, `javascript:`) fails the step before navigating.
  - `page.go`: per-viewport `vars`; `expect` polls `expectScript` until it passes, then fails with what it found; `read` polls `readScript` until the value is non-empty. The step note records what was read (`link = "..."`) and the URL a full-URL `goto` opened.
  - `scenario_test.go`: parse cases for both steps and every rejection; `TestGotoURLStaysOnTheDevServer`.
  - `browse_test.go`: fixture `/invite`; `TestRunPassesEveryKindOfExpect`, `TestRunFailsEachKindOfExpectSayingWhatItFound` (7 failure cases), `TestRunReadsValuesIntoVariablesForLaterSteps` (phone and 1280), `TestRunRefusesAGotoToAnotherOrigin`.
- **Docs and template:** `docs/browser-tool.md` (steps, safety rule, run.json notes, a v0.5.0 section), `template/.claude/skills/unslop-verify/bin/README.md`, `template/.claude/skills/unslop-verify/SKILL.md` (use `expect`/`read` instead of page.txt, screenshot pixels or curl).
- **Repo rules:** `AGENTS.md` adds the rule to save reports to `docs/reports/<YYYY-MM-DD>-<short-task-name>.md`. This file is the first one.

## Verified by

- `just check`: exit 0 (gofmt, vet, all Go tests including the browser tests against real Chrome (`internal/browse` 88s), shellcheck, no-silencing, dev-links, goreleaser check, build).
- **On a clone of tripmates** (`git clone ~/Projects/tripmates .tmp/tripmates`, at `fda779e`), using this build (`unslop v0.4.2-0.20261220211234-f4e82a191b35+dirty`) through the clone's `browser.sh`. The global mise config pins unslop 0.4.1, so I removed the pin from the clone's `mise.toml` and set `MISE_DISABLE_TOOLS=github:echjosc/unslop` for the runs. `browser.sh` then fell back to `.tmp/bin/unslop` on `PATH` and said so. Dev server: the clone's `devserver.sh start` → `http://localhost:3000/`.
  - Measuring run `20261220-211743-ffe887` (exit 1 on purpose): `expect ... width 1` reported `button.min-w-28.shrink-0.rounded is 112px wide and 42px high` at both widths.
  - **Main run `20261220-211830-53346c`, passed (exit 0) at phone and 1280.** Steps: create trip "Lisbon" as Ann → expect Copy link 112x42 → `read` Join link (`join_link = "http://localhost:3000/join/846600588d65df00d264736d2f07705c"` at phone) → click Copy link → expect the button contains "Copied" → expect it is still 112x42 → `goto {{join_link}}` (`opened http://localhost:3000/join/...`) → click Join trip with an empty name → expect `aria-invalid="true"` on Your name → fill Ben, join → wait for `/trips/*` → expect `main ul` contains "Ben (admin)" → `goto /join/not-a-real-invite` → wait for "Invite not found" → expect `form` absent. The one console error at each width is the 404 for the bad invite page itself (`requests` in run.json: only `/join/not-a-real-invite` answered 404).
    ```
    phone/page.txt sha256:47b4a3b17777bbded940dbccab262d65d943a830844c3c42f9fa2c552d6f18f7
    phone/final.png sha256:76cb474d92e7dbeef6c730705848b52247ba21677864f7f9f9f95053ea82ba36
    phone/after-copy.png sha256:db528a8e406dfb627e44d6187b7ee7834f77d631b17ce5f120fd5ba130189e56
    phone/empty-name.png sha256:50246300b8bd721379e0a44bdbee6b0403d1681aa89d2b784bfe1ca333a98b58
    phone/joined.png sha256:bbae140575ad2262511b093f167f75b90eadfffcfa52db123b12938258112fb0
    phone/bad-invite.png sha256:76cb474d92e7dbeef6c730705848b52247ba21677864f7f9f9f95053ea82ba36
    1280/page.txt sha256:47b4a3b17777bbded940dbccab262d65d943a830844c3c42f9fa2c552d6f18f7
    1280/final.png sha256:e9d59028eb9d0a5242dad267881b3a283ebf028976d0f6087a80bc983099768a
    1280/after-copy.png sha256:44cba44bdfffc63467bed55938745ab5eff6d46dedec1183bdf18c7eebf83e71
    1280/empty-name.png sha256:8b8519a06f561fd619829650af48275fd888c41f951a26885cfd5d78339126a9
    1280/joined.png sha256:873a5f92be4d9c8ebc38499db7f3c1b449b3c01b5ea46056bfd647981edc161f
    1280/bad-invite.png sha256:c57707ed42cb55e9516c1f39a38be4d34196f39baa3acfb83c4311ab3d3551b4
    ```
    `browser.sh show 20261220-211830-53346c` exited 0 with the same hashes and `browse: passed`.
  - An earlier version of that run (`20261220-211806-bd9813`, passed) read the button label right after the click and got "Copy link", while its screenshot showed "Copied". The width check could have run before the label changed, so it proved nothing. The main run waits for "Copied" before measuring.
  - Negative runs, to show the checks aren't vacuous (both exit 1, as intended): `20261220-211850-11c14f`: `expect form absent` on a valid invite → `form.mt-6.flex.flex-col is there and visible`. `20261220-211854-a0d10d`: `aria-invalid="true"` before submitting → `input.rounded.border.px-3 has no aria-invalid attribute, want "true"`.
  - Cleanup: `devserver.sh stop` → `stopped 6 processes; localhost:3000 is free.` I deleted `.tmp/tripmates` and `.tmp/bin`, so the evidence above lives on only in this report. `~/Projects/tripmates` is clean and still at `fda779e`.

## Not done / deferred

- `read` can't read a size, so "keeps its width" needs the width written into the scenario (learned from a failing `expect`). That works when the width is the same at every viewport, as it is here. A width that differs by viewport would need one scenario per viewport.
- `expect` needs an element locator. For text anywhere on the page, use `{"selector": "body", "contains": ...}` or `wait_for` text.

## Ladder suggestions

- I nearly reported a width check that ran before the click took effect. The bin README could add: after a click, `expect` the new state (like the new label) before measuring it. Docs only; I didn't change it.
- A user-level check on a tripmates clone needs a dev build of `unslop`, but the global mise pin wins over `PATH`. `just dev` could support the clone case, or `browser.sh` could take an explicit override like `UNSLOP_BIN`. That would be a new flag, so it needs a decision.

## Decisions for you

- Size tolerance is a fixed 1px, not configurable.
- `read` waits for a non-empty value and fails on timeout if it stays empty (a field filled in by script starts empty).
- `goto` also accepts a literal `http://` URL on the `--url` origin, not only one that comes from a variable.
