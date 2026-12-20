# The unslop command contract, for TanStack Start on Cloudflare Workers with pnpm. Managed by `unslop update`: don't edit this file.
# To change a recipe, define one with the same name in the Justfile: yours wins.
# To keep unslop's steps and add your own, make yours depend on unslop's: check-fast: _unslop-check-fast

# The D1 binding that setup and reset migrate (its d1_databases entry in wrangler.jsonc). Set it in the Justfile to change it.
d1_binding := "DB"

[default]
[private]
default:
    @just --list

# Install tools and dependencies, generate binding types, then apply local D1 migrations (safe to run repeatedly)
setup: _unslop-setup

# Run the project locally
dev: _unslop-dev

# Reset local state: Wrangler's local storage, then the D1 migrations again
reset: _unslop-reset

# Apply formatting and Biome's safe lint fixes (never its unsafe ones)
fix: _unslop-fix

# Run the unit tests with verbose output
test: _unslop-test

# Lint, format, build, typecheck and unit tests. Should take seconds.
check-fast: _unslop-check-fast

# Everything CI runs: the fast checks, which include the build. Vitest is required here.
check: _unslop-check

[private]
_unslop-setup:
    if [ -f mise.toml ]; then mise install; fi
    pnpm install
    pnpm wrangler types
    @just _migrate-local

[private]
_unslop-dev:
    pnpm dev

[private]
_unslop-reset:
    rm -rf .wrangler/state
    @just _migrate-local

[private]
_unslop-fix:
    pnpm biome check --write

[private]
_unslop-test:
    if [ ! -x node_modules/.bin/vitest ]; then echo "unslop: Vitest isn't installed. Add it with: pnpm add -D vitest, and keep vitest.config.ts: it runs unit tests without the Cloudflare plugin, which crashes Vitest." >&2; exit 1; fi
    @just _require-tests
    pnpm vitest run --reporter=verbose

# vite build is the production build, and it regenerates src/routeTree.gen.ts so new route files typecheck. The router CLI (tsr generate) leaves out TanStack Start's Register block, so it can't.
[private]
_unslop-check-fast:
    pnpm biome check
    pnpm vite build --logLevel warn
    pnpm tsc --noEmit
    if [ -x node_modules/.bin/vitest ]; then just _unit-tests; else echo "unslop: Vitest isn't installed, so check-fast skipped unit tests ('just check' fails until it is). Add it with: pnpm add -D vitest, and keep vitest.config.ts." >&2; fi

[private]
_unslop-check: check-fast
    if [ ! -x node_modules/.bin/vitest ]; then echo "unslop: Vitest isn't installed. Add it with: pnpm add -D vitest, and keep vitest.config.ts: it runs unit tests without the Cloudflare plugin, which crashes Vitest." >&2; exit 1; fi

# Run unit tests, failing with a clear message while there are none
[private]
_unit-tests: _require-tests
    pnpm vitest run

[private]
_require-tests:
    @test_files=$(pnpm vitest list --filesOnly) && if [ -z "$test_files" ]; then echo "unslop: no tests yet: the first feature should add them. Vitest found no test files, so check-fast, check and test fail until it does." >&2; exit 1; fi

# Apply D1 migrations locally, only if wrangler.jsonc declares a D1 database and migrations/ exists
[private]
_migrate-local:
    if grep -qs '"d1_databases"' wrangler.jsonc && [ -d migrations ]; then pnpm wrangler d1 migrations apply {{d1_binding}} --local; fi
