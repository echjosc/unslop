# TanStack Start on Cloudflare Workers

`unslop init --stack tanstack-start-cloudflare` writes these recipes into the Justfile, and adds Node and pnpm to `mise.toml`.

## Recipes

```just
d1_binding := "DB"

setup:
    if [ -f mise.toml ]; then mise install; fi
    pnpm install
    @just _migrate-local      # pnpm wrangler d1 migrations apply {{d1_binding}} --local, if wrangler.jsonc declares a D1 database

dev:
    pnpm dev

reset:
    rm -rf .wrangler/state
    @just _migrate-local

check-fast:
    pnpm biome check
    pnpm tsc --noEmit
    pnpm vitest run           # skipped, with a message, while Vitest isn't installed

check: check-fast
    # fails while Vitest isn't installed
    pnpm build
```

Set `d1_binding` at the top of the Justfile to your D1 binding's name if it isn't `DB`.

The stack also adds `vitest.config.ts`, which runs unit tests without the Cloudflare plugin. Vitest loads `vite.config.ts` otherwise, and the plugin crashes it with "depsOptimizer is required in dev mode". Its `resolve.tsconfigPaths` option needs Vite 8.

## First run on a fresh scaffold

Start the app with TanStack's CLI, which is the scaffold this stack is verified against:

```sh
pnpm dlx @tanstack/cli@latest create my-app --framework React --package-manager pnpm --deployment cloudflare --toolchain biome --no-git --non-interactive
cd my-app && git init
```

Cloudflare's create command (`pnpm create cloudflare --framework=tanstack-start`) doesn't include Biome with its defaults, so `just check-fast` can't run on it.

The fresh app fails `pnpm biome check` before you change anything: its `biome.json` is for an older Biome than the one it installs, and the generated files aren't formatted to it. Fix both:

```sh
pnpm biome migrate --write   # update biome.json to the installed Biome
pnpm biome check --write     # apply formatting and import order
```

One error remains: `lint/security/noDangerouslySetInnerHtml` on the theme script in `src/routes/__root.tsx`. The script sets the light or dark theme before the page paints, so removing it isn't free. Decide how to handle it; `just check-fast` fails until you do.

Then add Vitest, which `just check` requires:

```sh
pnpm add -D vitest
```

For tests that need the Workers runtime (bindings, D1, KV), use `@cloudflare/vitest-pool-workers` instead of plain Vitest.

## Checks worth adding early

- **Playwright smoke tests:** every route returns 200 with no console errors, run against `pnpm dev` or `wrangler dev`.
- **axe** accessibility checks in Playwright.
- **`worker-configuration.d.ts` is up to date:** run `pnpm wrangler types`, then fail on `git diff --exit-code worker-configuration.d.ts`. A stale file means the types no longer match your bindings.
- **`cloudflare:workers` is never imported from client code.** It only exists on the server; imported from a component, it breaks the client build or leaks server code. Enforce it with a Biome `noRestrictedImports` rule scoped to client folders, or a grep in `check-fast` that fails on a match outside server files.

## Verification

- A `screenshot` tool in `.claude/skills/unslop-verify/bin/` that captures routes at mobile and desktop widths.
- For anything that touches D1, verify against local state: `just reset`, then exercise the feature and query the result with `pnpm wrangler d1 execute DB --local --command "..."`.
