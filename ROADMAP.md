## Now

- Template AGENTS.md and the verify skill: a break-it check must keep the code compiling and name the test expected to fail; plans and quickstarts write break-it steps that way (hit in tripmates 001 and 003)

## Next

- Installer cleanup (docs/update.md phase 6): one engine for init and update; stacks supply only their extra settings entries instead of a full copy of settings.json; no specify-cli line under --no-speckit
- serverfn.sh: optional member cookie jar (`--cookie-jar <path>`, read and written like curl's `-b`/`-c`) and a plain-JSON output mode that decodes seroval, so member-side checks stop hand-building fn_id and payloads (hit in tripmates 004 and 005)
- Quickstart rule in the template: a scenario run during a setup phase checks only what exists by the end of that phase; later fields go to that phase's checkpoint (hit in tripmates 005 T001)
- browser.sh: fake replies can carry headers; a fail-once option

## Later

- Second repo on a different stack (Go or PHP work repo) to prove the base template is generic
- Trust ledger: log each task's reviewer verdict, my verdict and reverts, to decide when an area can move up a stage
- Pin tool versions (Spec Kit especially) instead of "latest"
- Weekly scheduled CI job: scaffold a fresh TanStack Start app with the stack and run check-fast, to catch scaffold drift
- browser.sh engine: if chromedp gaps keep appearing, swap the engine to Playwright while keeping the scenario/evidence/check layer
- Docs: verification as its own rung in METHOD.md; check which ideas come from poteto's talk vs her written post
- Lite redesign, only if lite gets used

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
