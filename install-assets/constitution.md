# Constitution

This project follows the unslop method. The rules agents must follow live in `AGENTS.md`, and building-block contracts live in `contracts/`. This file states the principles Spec Kit plans against. It does not repeat the rules: when they disagree, `AGENTS.md` and `contracts/` win.

## Core Principles

### I. Verified, not claimed

Every feature has a stated way to prove it works the way a user experiences it. Plans include how each user story will be verified (see `docs/FEATURE-MAP.md` and the `unslop-verify` skill). "Tests pass" alone is not done. A break-it check in a plan or quickstart names the unit test expected to fail and is written so it still compiles.

### II. Enforce, don't remind

When a plan introduces a rule that matters, it also plans the check that enforces it (a type, lint rule, test or CI step). Prefer making mistakes impossible over documenting them.

### III. One paved road

Plans reuse the repo's existing patterns and helpers. A plan that adds a second way to do something must say why the existing way can't work, and plan the migration.

### IV. Small, owned tasks

Tasks are small enough to review in one sitting. Each task names the files it owns. Mark a task `[P]` only when it touches no files that another `[P]` task touches. Shared foundations (schemas, config, renames) are separate tasks that run first, alone.

### V. The repo is memory

Nothing is planned that leaves a pattern we wouldn't want copied: no workaround comments, no "temporary" hacks, no commented-out code.

## Governance

Only the project owner changes this file, `AGENTS.md` or `contracts/`. Agents propose changes in their reports.

**Version**: 1.1.0 | **Ratified**: TODO(RATIFICATION_DATE) | **Last Amended**: TODO(RATIFICATION_DATE)
