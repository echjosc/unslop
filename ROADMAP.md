## Now

- update phase 6 (docs/update.md): one plan-then-apply engine for init and update; no specify-cli line in mise.toml under --no-speckit; template settings deny `git add`

## Next

- Stack recipes: `just fix` (apply formatting and safe lint fixes) and `just test` (unit tests, verbose), so agents don't go off-road to format or to watch tests fail first (tripmates 002 Phase 2)
- Agents save each task report in the repo (e.g. specs/<feature>/reports/phase-N.md), and the reviewer reads them and runs browser.sh show on every run id; today reports live only in chat, so reviewers can't check earlier evidence (tripmates 002 review)
- Machine-readable owned paths per task, checked against the diff (suggested by the reviewer in both tripmates 001 and 002)
- Template AGENTS.md: agents never suggest the `owner:` commit prefix for their own work (agents suggested it five times across unslop and tripmates)
- Tests check Result values instead of output text (the "5 to add" matched "15 to add" finding)
- Lite redesign: keep the verification side (verify skill, FEATURE-MAP), drop planning (Spec Kit, ROADMAP, contracts), give lite its own AGENTS.md overlay, and test that every path AGENTS.md mentions is installed
- browser.sh: an expect step (selector exists / absent / attribute equals / text contains) and a way to read an input's value and reuse it in a later step, so agents stop using clicks as assertions and curl to read values (tripmates 002)
- tanstack-start-cloudflare: a verify tool to call a server function directly (function name + JSON data → status and decoded body, with the right encoding and same-origin headers), so agents stop hand-building seroval bodies (needed in tripmates 001 and 002)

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
- tanstack-start-cloudflare: `just db-query "<sql>"` opening the local D1 SQLite file with sqlite3 -readonly, so agents can inspect data without approval and without write access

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
