# Stack notes

The harness is the same in every repo. What changes per stack is what the Justfile recipes run and which checks are worth adding first. These notes are starting points, not requirements.

The recipes come from `.unslop/recipes.just`, which unslop manages, through an `import` in the Justfile. To implement or change a recipe, define one with the same name in the Justfile: yours replaces unslop's. To keep unslop's steps and add your own, depend on its private copy, for example `check-fast: _unslop-check-fast`. This needs just 1.43.0 or later (the first with the `[default]` attribute); unslop's `mise.toml` installs the latest.

| Stack | Notes |
|---|---|
| Astro sites, Astro platforms | [astro.md](astro.md) |
| Frontend apps (React, Vite, WXT) | [frontend.md](frontend.md) |
| Go services and CLIs | [go.md](go.md) |
| PHP apps | [php.md](php.md) |
| TanStack Start on Cloudflare Workers (`unslop init --stack tanstack-start-cloudflare`) | [tanstack-start-cloudflare.md](tanstack-start-cloudflare.md) |

## Rules that apply to every stack

- **`check-fast` should take seconds.** It runs every time an agent tries to finish. If it's slow, agents wait and you'll be tempted to skip it.
- **`check` is exactly what CI runs.** Never let CI do something `just check` doesn't, or "passes locally" stops meaning anything.
- **`fix` applies only safe fixes.** Formatting and the lint fixes your tools mark safe, never unsafe or risky ones: agents run it without reviewing each change.
- **`fix` and `test` take no arguments.** `just` is allow-listed for agents, so an argument passed through to a tool could point it at arbitrary config.
- **Prove each check fails.** After adding a check, break something on purpose, confirm the check catches it with a clear message, then revert. A check you've never seen fail might not work.
- **Use baselines for legacy code.** On an existing codebase, record today's violations in a baseline and require new code to be clean. Then clean up in separate tasks.
