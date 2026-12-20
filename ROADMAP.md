## Now

- update phase 6 (docs/update.md): one plan-then-apply engine for init and update; no specify-cli line in mise.toml under --no-speckit; template settings deny `git add`

## Next

- Stacks supply only their extra settings entries (merged by init/update) instead of a full copy of the template's settings.json (tanstack stack copies it for serverfn.sh)
- Machine-readable owned paths per task, checked against the diff; also check that every finished tasks.md phase has a report file, and that projects don't add parameters to fix/test (reviewer suggestions in tripmates 001, 002 and the v0.5.0 batch)
- tanstack-start-cloudflare: `just db-query "<sql>"` opening the local D1 SQLite file with sqlite3 -readonly, so agents can inspect data without approval and without write access (needed in tripmates 002 and 003)
- Tests check Result values instead of output text (the "5 to add" matched "15 to add" finding)
- Lite redesign: keep the verification side (verify skill, FEATURE-MAP), drop planning (Spec Kit, ROADMAP, contracts), give lite its own AGENTS.md overlay, and test that every path AGENTS.md mentions is installed
- Template AGENTS.md and the verify skill: a break-it check must keep the code compiling and name the test expected to fail; plans and quickstarts must write break-it steps that way (tripmates 001 and 003 both had naive "set X to false" steps caught by the type checker before any test ran)

## Later

- Stop hook: block only done reports, not every turn
- Stacks ship a silencing-comment check for their own tools (biome-ignore, @ts-ignore, @ts-expect-error, eslint-disable)
- Trust ledger + findings log, built together:
  - ledger: each task's area, reviewer verdict, my verdict and reverts; summarize by area to decide stage moves
  - findings: Stop hook blocks, permission prompts and report ladder suggestions, logged per repo in the git dir
  - `unslop findings` groups findings across repos and shows what's hit twice
- Second repo on a different stack (Go or PHP work repo) to prove the base template is generic
- METHOD.md: add verification as its own rung on the correction ladder
- Check the poteto credits: which ideas come from the talk and which from her written post
- Pin tool versions (Spec Kit especially) instead of "latest"
- tanstack-start-cloudflare stack: evaluate Cloudflare's `cf` CLI as a replacement for wrangler (wrangler now warns that `cf` 1.0 is the recommended default)
- Weekly scheduled CI job: scaffold a fresh TanStack Start app with the stack and run check-fast, to catch scaffold drift
- browser.sh: match request bodies (e.g. GraphQL operationName)
- Codex support: generate .codex/ (hooks.json, reviewer agent) from the template, like .claude/
- browser.sh engine: if chromedp gaps keep appearing (date inputs were the first), swap the engine to Playwright while keeping the scenario/evidence/check layer
- .goreleaser.yaml: filter "^owner:" commits out of release changelogs
- browser.sh: set range/color inputs; error message points checkboxes and radios to click
- browser.sh: grant or deny clipboard permission per scenario and read the clipboard (expect_clipboard), so copy features can be proven both ways (tripmates copy button)
- browser.sh: read the current URL into a variable, so a scenario can reopen a page it just created (tripmates 003)
- serverfn.sh: an optional cookie jar, so direct calls can act as a known device (tripmates 003)

## Done

- scratch.sh: one paved road for scratch files, with no permission prompts (2026-12-19)
- scratch.sh follow-ups: shellcheck every .sh automatically, lock the allow rules with a test, document the mise ceiling for scratch projects (2026-12-19)
- tanstack-start-cloudflare follow-ups: ship vitest.config.ts, Biome first-run step, Vitest message mentions the config (2026-12-19)
- Stop hook: skip check-fast when only docs/specs changed; warn when a dev server is still running (2026-12-19)
- tanstack-start-cloudflare: first-run lessons from tripmates (2026-12-19)
- Template fixes from tripmates 001: deny just dev and .dev.vars, tracked-secret checks, reviewer runs devserver.sh, owner: commits (2026-12-19)
- Browser verification tool: browser.sh + `unslop browse` (run, show, rerun) with chromedp, Chrome per viewport, hydration waits, intercepts, expect_requests, phone checks, console errors, evidence in the git dir; reviewer checks run ids and hashes (2026-12-19)
- unslop update: ownership classes, hashes in .unslop.json, AGENTS.md unslop block, Justfile importing .unslop/recipes.just, settings and mise merges, legacy migration for v0.1.0–v0.3.0; verified on a clone of tripmates (2026-12-20)
- Browser tool fixes from tripmates 002: fill works on date/time inputs and fails loudly when a value doesn't stick; <select> support; browser.sh runs the version pinned in mise.toml → release v0.4.1 (2026-12-20)
- v0.5.0: owner: rule, just fix/test, reports saved in the repo, browser.sh expect/read/variables, serverfn.sh for TanStack server functions, UNSLOP_BIN (2026-12-20)
