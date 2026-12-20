## Now

- Browser verification tool (browser.sh + `unslop browse`), in three phases:
  - phase 2: intercept (delay, fail), expect_requests, targeting server functions, late console messages, CI fails instead of skipping without Chrome
  - phase 3: show and rerun; the reviewer checks run ids and hashes; the verify skill names the tool for UI changes

## Next

- unslop update: reapply the template and stack to an installed repo using .unslop.json (every release now pins unslop in mise.toml, so each release means a hand merge in every repo until this exists)
- Tests check Result values instead of output text (the "5 to add" matched "15 to add" finding)
- Lite redesign: keep the verification side (verify skill, FEATURE-MAP), drop planning (Spec Kit, ROADMAP, contracts), give lite its own AGENTS.md overlay, and test that every path AGENTS.md mentions is installed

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
- browser.sh: fill support for <select>

## Done

- scratch.sh: one paved road for scratch files, with no permission prompts (2026-12-19)
- scratch.sh follow-ups: shellcheck every .sh automatically, lock the allow rules with a test, document the mise ceiling for scratch projects (2026-12-19)
- tanstack-start-cloudflare follow-ups: ship vitest.config.ts, Biome first-run step, Vitest message mentions the config (2026-12-19)
- Stop hook: skip check-fast when only docs/specs changed; warn when a dev server is still running (2026-12-19)
- tanstack-start-cloudflare: first-run lessons from tripmates (2026-12-19)
- Template fixes from tripmates 001: deny just dev and .dev.vars, tracked-secret checks, reviewer runs devserver.sh, owner: commits (2026-12-19)
- Browser tool phase 1: browser.sh + `unslop browse run` with chromedp, viewports, steps, phone checks, console errors, evidence in the git dir; unslop pinned in mise.toml by init (2026-12-19)