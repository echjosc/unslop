# Astro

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
    pnpm turbo run lint typecheck test --affected --continue   # or plain pnpm scripts without Turborepo

check:
    pnpm turbo run lint typecheck test build --continue
    pnpm exec playwright test
```

## Checks worth adding early

- **`astro check`** for types, including the frontmatter in `.astro` files (plain `tsc` can't see inside them).
- **ESLint** with `eslint-plugin-astro`, including its rule against `set:html`.
- **Stylelint** with rules for design tokens: no hex, rgb, hsl or named colors outside the tokens file; `font-family` only through `var()`.
- **A check that every `var(--token)` used is actually defined.** Undefined custom properties fail silently in the browser.
- **Playwright smoke tests:** every route returns 200 with no console errors.
- **axe** accessibility checks in Playwright.
- **Lighthouse CI budgets** for LCP, CLS and JavaScript size, if performance matters.

## Verification

- `.claude/skills/unslop-verify/bin/browser.sh` checks pages at phone and desktop widths and keeps screenshots. It needs Chrome or Chromium installed.
- A demo page per component or section that renders every fixture, so agents can look at all states at once.
