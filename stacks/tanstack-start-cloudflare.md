# TanStack Start on Cloudflare Workers

`unslop init --stack tanstack-start-cloudflare` writes these recipes into `.unslop/recipes.just`, which the Justfile imports, adds Node and pnpm to `mise.toml`, and adds `serverfn.sh` to `.claude/skills/unslop-verify/bin/` with its allow rule in `.claude/settings.json` (see [Verification](#verification)).

## Recipes

Each public recipe in `.unslop/recipes.just` only depends on a private one, `_unslop-<recipe>`, that holds unslop's steps. `unslop update` replaces this file, so don't edit it:

```just
d1_binding := "DB"

setup: _unslop-setup
dev: _unslop-dev
reset: _unslop-reset
fix: _unslop-fix
test: _unslop-test
check-fast: _unslop-check-fast
check: _unslop-check

_unslop-setup:
    if [ -f mise.toml ]; then mise install; fi
    pnpm install
    pnpm wrangler types       # worker-configuration.d.ts: types for your bindings
    @just _migrate-local      # pnpm wrangler d1 migrations apply {{d1_binding}} --local, if wrangler.jsonc declares a D1 database and migrations/ exists

_unslop-dev:
    pnpm dev

_unslop-reset:
    rm -rf .wrangler/state
    @just _migrate-local

_unslop-fix:
    pnpm biome check --write  # formatting, import order and Biome's safe fixes; never --unsafe

_unslop-test:
    pnpm vitest run --reporter=verbose   # fails while Vitest isn't installed or there are no test files

_unslop-check-fast:
    pnpm biome check
    pnpm vite build --logLevel warn   # the build; also regenerates src/routeTree.gen.ts, so new route files typecheck
    pnpm tsc --noEmit
    pnpm vitest run           # skipped, with a message, while Vitest isn't installed; fails while there are no test files

_unslop-check: check-fast
    # fails while Vitest isn't installed; check-fast already built the app
```

(Simplified: the real file marks the `_unslop-*` recipes `[private]` and has the doc comments `just --list` shows.)

Change things in the Justfile, below its `import`. A recipe or variable defined there wins over the one in `.unslop/recipes.just`:

```just
d1_binding := "TRIPS_DB"   # your D1 binding, if it isn't DB

# Lint, format, build, typecheck and unit tests, then the CSS lint
check-fast: _unslop-check-fast
    pnpm lint:css

# Run the project in Wrangler's dev server
dev:
    pnpm wrangler dev
```

- `check-fast` keeps unslop's steps and adds one: it depends on `_unslop-check-fast`, so it keeps getting unslop's fixes when you run `unslop update`.
- `dev` replaces unslop's steps entirely, because it doesn't depend on `_unslop-dev`. It's yours to maintain.
- The comment above each recipe is what `just --list` shows for it.
- `just _unslop-check-fast` runs unslop's version on its own.

`check-fast` regenerates the route tree with `vite build` because TanStack Router's CLI (`tsr generate`) writes a route tree without TanStack Start's `Register` block, so it can't stand in for the Start plugin. On a fresh app the build takes about two seconds.

The stack also adds `vitest.config.ts`, which runs unit tests without the Cloudflare plugin. Vitest loads `vite.config.ts` otherwise, and the plugin crashes it with "depsOptimizer is required in dev mode". Its `resolve.tsconfigPaths` option needs Vite 8.

## First run on a fresh scaffold

Start the app with TanStack's CLI, which is the scaffold this stack is verified against. Solid works as well as React: use `--framework Solid`.

```sh
pnpm dlx @tanstack/cli@latest create my-app --framework React --package-manager pnpm --deployment cloudflare --toolchain biome --no-git --non-interactive
cd my-app && git init
unslop init --stack tanstack-start-cloudflare
```

Cloudflare's create command (`pnpm create cloudflare --framework=tanstack-start`) doesn't include Biome with its defaults, so `just check-fast` can't run on it.

Keep Cloudflare's local secrets out of git. They live in `.dev.vars` (and `.dev.vars.<environment>`), which the scaffold's `.gitignore` doesn't cover:

```sh
echo '.dev.vars*' >> .gitignore
```

### Biome

The fresh app fails `pnpm biome check` before you change anything: the generated files aren't formatted to its Biome config, and on React its `biome.json` is also for an older Biome than the one it installs. Fix both:

```sh
pnpm biome migrate --write   # update biome.json to the installed Biome ("no migration needed" is fine)
just fix                     # apply formatting, import order and Biome's safe fixes
```

One error remains in `src/routes/__root.tsx`, and it depends on the framework:

- **React:** `lint/security/noDangerouslySetInnerHtml` on the theme script. The script sets the light or dark theme before the page paints, so removing it isn't free. Decide how to handle it; `just check-fast` fails until you do.
- **Solid:** `lint/a11y/useHtmlLang`: the `<html>` element has no `lang`. Give it your app's language, such as `<html lang="en">`.

### Types

`wrangler types` suggests `@types/node`; add it only if tsc can't find Node types:

```sh
pnpm add -D @types/node
```

### Vitest

Add Vitest, which `just check` requires:

```sh
pnpm add -D vitest
```

There are no tests until the first feature adds them, so `just check-fast`, `just check` and `just test` fail with "no tests yet" until then. That's on purpose: don't add a placeholder test to turn them green.

On Solid, component tests need Solid's Vite plugin in `vitest.config.ts` (`vite-plugin-solid`, which the scaffold already installs), or Vitest fails to parse their JSX. The plugin runs tests in jsdom, so add it too, or every Vitest run fails with "Cannot find dependency 'jsdom'":

```sh
pnpm add -D jsdom
```

```ts
import solid from "vite-plugin-solid";
import { defineConfig } from "vitest/config";

export default defineConfig({
	plugins: [solid()],
	resolve: { tsconfigPaths: true },
});
```

For tests that need the Workers runtime (bindings, D1, KV), use `@cloudflare/vitest-pool-workers` instead of plain Vitest.

### TanStack's skills for agents

TanStack ships agent skills inside its packages. A scaffold run interactively adds a TanStack Intent block to `AGENTS.md` that tells agents to load them through `@tanstack/intent`, which isn't installed. Replace that block (or, if the scaffold didn't write one, add this section) with direct paths to the skills. These paths are the same for React and Solid:

```md
## TanStack skills

Read the relevant SKILL.md before working on routing or server code:

- Start (server functions, middleware, server routes, execution model, deployment):
  node_modules/.pnpm/node_modules/@tanstack/start-client-core/skills/start-core/SKILL.md,
  and its subfolders, such as
  node_modules/.pnpm/node_modules/@tanstack/start-client-core/skills/start-core/server-functions/SKILL.md
- Router (data loading, navigation, search and path params, type safety, SSR):
  node_modules/.pnpm/node_modules/@tanstack/router-core/skills/router-core/SKILL.md,
  and its subfolders in node_modules/.pnpm/node_modules/@tanstack/router-core/skills/router-core/
```

### D1

To add a D1 database, first check which Cloudflare account Wrangler is logged in to, since the database is created there:

```sh
pnpm wrangler whoami
pnpm wrangler d1 create <name>
```

Let Wrangler add the database to `wrangler.jsonc`. Name the binding `DB`, or set `d1_binding` in the Justfile to the name you choose. When it asks whether to connect to the remote resource for local development, answer N: local dev and `just reset` should use local state, not your real database.

Then run `just setup`. It regenerates the binding types, and it applies migrations once `migrations/` exists; create the first one with `pnpm wrangler d1 migrations create DB <name>`.

## Checks worth adding early

- **Playwright smoke tests:** every route returns 200 with no console errors, run against `pnpm dev` or `wrangler dev`.
- **axe** accessibility checks in Playwright.
- **`worker-configuration.d.ts` is up to date:** run `pnpm wrangler types`, then fail on `git diff --exit-code worker-configuration.d.ts`. A stale file means the types no longer match your bindings.
- **`cloudflare:workers` is never imported from client code.** It only exists on the server; imported from a component, it breaks the client build or leaks server code. Enforce it with a Biome `noRestrictedImports` rule scoped to client folders, or a grep in `check-fast` that fails on a match outside server files.

## Verification

- `.claude/skills/unslop-verify/bin/browser.sh` checks routes at phone and desktop widths and keeps screenshots. It needs Chrome or Chromium installed.
- Server functions: on the dev server, the client calls a `createServerFn` with `POST /_serverFn/<id>`, where the id is base64url JSON naming the file and export, like `{"file":"/src/routes/trip.tsx?tss-serverfn-split","export":"createTrip_createServerFn_handler"}`. Target one in `intercept` or `expect_requests` by its name: `{"method": "POST", "path": "/_serverFn/*", "contains": "createTrip", ...}`. run.json's `"requests"` shows each one's decoded id. (Checked on TanStack Start 1.170.)
- To call a server function directly (an unhappy path the form can't reach, a refused input, the data before and after), use `.claude/skills/unslop-verify/bin/serverfn.sh --url <URL from devserver.sh> <name> '<input JSON>'`, from the repo root like the other tools, never `curl`. It prints the request, the HTTP status and the decoded result or error, and exits 0 for a result and 1 for an error. A refused call is HTTP 200 with the error inside the encoded body, so judge a call by its exit code and its `error:` line, never by the status:

  ```
  $ .claude/skills/unslop-verify/bin/serverfn.sh --url http://localhost:3000/ joinTrip '{"inviteToken":"0000","memberName":"Ben"}'
  POST /_serverFn/eyJmaWxlIjoi...
    (joinTrip in src/trips/trips.functions.ts, input {"inviteToken":"0000","memberName":"Ben"})
  status: 200
  error: Error: Invite not found
  ```

  It finds the function by name: the one file under `src/` with `export const <name> = createServerFn(...)`, whose `method` (GET by default) decides whether the input goes in the body or in `?payload=`. The id is the dev server's, base64url JSON of that file and `<name>_createServerFn_handler`, so it works only against `pnpm dev`, not a production build. It sends the headers the app's client sends (`origin` and `sec-fetch-site: same-origin`, without which the server answers 403, and `x-tsr-serverFn: true`). It encodes and decodes with the `seroval` and `@tanstack/router-core` that the app's `@tanstack/react-start` (or `solid-start`, `vue-start`) uses, from `node_modules`, so run `just setup` first; without them it exits 3. Arguments are data: the name must be an identifier, the input is parsed as JSON, and only a local `http://` URL is accepted. A streamed result (one holding a promise or a stream) isn't decoded; it prints the raw body and exits 1.
- Pages are server-rendered, so acting before React hydrates would submit a form natively (a `GET` to the same page with `?`) or type into an input that hydration then resets. `browser.sh` waits for that after each page load (quiet network, idle page), so a scenario can `fill` and `click` straight after `goto`. If a step still seems to do nothing, look for a native `GET` to the same page in run.json's `"requests"`.
- For anything that touches D1, verify against local state: `just reset`, then exercise the feature and query the result with `pnpm wrangler d1 execute DB --local --command "..."`.
