# Frontend apps (React, Vite, WXT)

## Recipes

```just
setup:
    mise install
    pnpm install

dev:
    pnpm dev

fix:
    pnpm exec prettier --write .
    pnpm exec eslint --fix .   # safe fixes only; never --fix-type suggestion

test:
    pnpm vitest run --reporter=verbose

check-fast:
    pnpm lint
    pnpm typecheck      # tsc --noEmit
    pnpm test --run     # Vitest, changed files if your setup supports it

check:
    pnpm lint
    pnpm typecheck
    pnpm test --run
    pnpm build
    pnpm exec playwright test
```

## Checks worth adding early

- **TypeScript strict mode.** It makes many mistakes impossible, the top of the correction ladder.
- **ESLint** with React hooks rules, and import-boundary rules for areas that must stay separate (for example, an extension's background code never importing UI code).
- **No `any`, no `@ts-ignore`** without a lint error, so agents can't silence the type checker.
- **Component tests** with Testing Library for behavior, not snapshots.
- **Playwright** for the main user flows.

## Verification

- `.claude/skills/unslop-verify/bin/browser.sh` opens the app at phone and desktop widths and screenshots key screens.
- For browser extensions: a scripted way to load the extension in a test browser and open its popup or pages.
