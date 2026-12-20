## Now

- tanstack-start-cloudflare: lessons from tripmates' first setup
  - init's next steps point to the stack's first-run notes
  - first-run notes cover: no tests until the first feature; D1 (wrangler whoami, d1 create, answer N to remote, binding DB); replacing the scaffold's Intent block with direct skill paths; Solid works too, but component tests need Solid's Vite plugin; .dev.vars* in .gitignore
  - stack setup runs `pnpm wrangler types`; notes mention @types/node with nodejs_compat
  - `_migrate-local` only runs when D1 is declared and `migrations/` exists
  - check-fast regenerates the route tree before tsc, so new route files don't fail the type check
  - check-fast and check fail with a clear unslop message when there are no tests yet

## Next

- Template fixes from tripmates 001:
  - settings deny `Bash(just dev:*)` so agents must use devserver.sh (agents started just dev directly twice)
  - settings deny reading `.dev.vars` and `.dev.vars.*`
  - just check fails if git tracks any .env* or .dev.vars* file
  - unslop-reviewer couldn't run devserver.sh (blocked by a permission check); fix so the reviewer can verify like a user
  - owner edits look like agent edits in review; the reviewer treats "owner:" commits as approved
- bin/browser.sh: URL + viewport width (with phone emulation) + steps (fill, click, wait for path) → page text and PNG; fails on a missing viewport meta tag or sideways scroll at 375px; evidence saved in specs/<feature>/evidence/ so reviewers can check it (tripmates agents improvised one four times)
- Tests check Result values instead of output text (the "5 to add" matched "15 to add" finding)
- Lite redesign: keep the verification side (verify skill, FEATURE-MAP), drop planning (Spec Kit, ROADMAP, contracts), give lite its own AGENTS.md overlay, and test that every path AGENTS.md mentions is installed

## Later

- Stop hook: block only done reports, not every turn
- Stacks ship a silencing-comment check for their own tools (biome-ignore, @ts-ignore, @ts-expect-error, eslint-disable)
- Trust ledger + findings log, built together:
  - ledger: each task's area, reviewer verdict, my verdict and reverts; summarize by area to decide stage moves
  - findings: Stop hook blocks, permission prompts and report ladder suggestions, logged per repo in the git dir
  - `unslop findings` groups findings across repos and shows what's hit twice
- unslop update: reapply the template and stack to an installed repo using .unslop.json
- Second repo on a different stack (Go or PHP work repo) to prove the base template is generic
- METHOD.md: add verification as its own rung on the correction ladder
- Check the poteto credits: which ideas come from the talk and which from her written post
- Pin tool versions (Spec Kit especially) instead of "latest"
- tanstack-start-cloudflare stack: evaluate Cloudflare's `cf` CLI as a replacement for wrangler (wrangler now warns that `cf` 1.0 is the recommended default)
- Weekly scheduled CI job: scaffold a fresh TanStack Start app with the stack and run check-fast, to catch scaffold drift
- Template deny rules also block `.env.example` / `.dev.vars.example`; document the naming convention (e.g. `env.example`) in AGENTS.md or the stack notes

## Done

- scratch.sh: one paved road for scratch files, with no permission prompts (2026-12-19)
- scratch.sh follow-ups: shellcheck every .sh automatically, lock the allow rules with a test, document the mise ceiling for scratch projects (2026-12-19)
- tanstack-start-cloudflare follow-ups: ship vitest.config.ts, Biome first-run step, Vitest message mentions the config (2026-12-19)
- Stop hook: skip check-fast when only docs/specs changed; warn when a dev server is still running (2026-12-19)