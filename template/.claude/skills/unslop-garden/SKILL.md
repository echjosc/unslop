---
name: unslop-garden
description: Read-only sweep of the repo for anti-patterns agents would copy (workarounds, commented-out code, duplicate ways of doing the same thing, contract drift) with proposed fixes up the correction ladder. Use periodically, after a batch of merges, or when asked to "garden" the repo.
---

# Garden the repo

Agents copy what they see. Find what you wouldn't want copied before it spreads. This is a read-only task: report, don't fix.

## Look for

- **Workarounds:** comments explaining around a bug, `// TODO: hack`, `@ts-ignore`, `eslint-disable`, `noqa`, skipped tests, swallowed errors.
- **Dead weight:** commented-out code, unused exports, leftover debug output.
- **Second roads:** two or more ways of doing the same thing (two fetch helpers, two date libraries, two error-handling styles). Note which one is the paved road.
- **Contract drift:** building blocks that don't follow their contract in `contracts/`.
- **Boundary leaks:** imports that cross areas that should stay separate.
- **Copied fixes:** the same small fix pasted in several places instead of solved once.
- **Harness gaps:** checks that are slow, skipped or commonly failing; verification tools that are broken; `docs/FEATURE-MAP.md` entries that are stale.

## Report

Group findings by type, most widespread first. For each:

- what and where (file paths, a count if it's widespread)
- why it matters (what an agent would copy)
- the proposed fix, as high on the correction ladder as practical (see the `unslop-ladder` skill): make it impossible, a check, then a rule

End with the three changes that would prevent the most future slop.
