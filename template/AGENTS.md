# AGENTS.md

## What this repo is

<!-- Replace with 2–3 sentences: what this project is, who uses it, and anything an agent must know before touching it. -->

<!-- unslop:start (managed by `unslop update`; put this repo's rules outside this block) -->
This repo follows the unslop method (`METHOD.md` in the unslop repo). These rules apply to every agent session, on every task.

## How work flows

- `ROADMAP.md` lists what's being worked on now, next and later.
- Features are planned with Spec Kit in `specs/<NNN-feature>/`: `spec.md` → `plan.md` → `tasks.md`. If your task comes from a `tasks.md`, read that feature's `spec.md` and `plan.md` first.
- Changes that are a single small task (a typo, a one-file fix, a dependency bump) don't need a spec.
- `contracts/` defines what "correct" looks like for this repo's building blocks. Read the relevant contract before building one.
- `docs/FEATURE-MAP.md` says how to reach and exercise each feature. Use it to verify your work.

## Commands

Use only these. Don't invent other ways to install, run, reset or check things.

| Command | What it does |
|---|---|
| `just setup` | Install pinned tools and dependencies. Run it first in any fresh checkout or worktree. |
| `just dev` | Run the project locally. |
| `just reset` | Reset local state (databases, caches, generated files). |
| `just fix` | Apply formatting and safe lint fixes. Use it instead of running a formatter yourself. |
| `just test` | Run the unit tests with verbose output. |
| `just check-fast` | Fast checks on what changed. Runs automatically when you try to finish. |
| `just check` | Everything CI runs. Must pass before a task is done. |

## Definition of done

A task is done only when all of these are true:

1. Every acceptance criterion in the task is met.
2. `just check` passes.
3. **You verified it works the way a user would use it** (use the `unslop-verify` skill) and your report includes the evidence: output, screenshot, trace, measured number.
4. You changed files only inside the paths your task owns.
5. If you needed to change something outside your paths, a contract, or a shared pattern, you stopped and asked instead.

## Hard rules

- **Never write git history.** No `git commit`, `git push`, `git rebase`, `git reset --hard`. Leave changes in the working tree for review.
- **Never suggest the `owner:` commit prefix for your work.** `owner:` marks commits where the human edited files themselves, and the reviewer doesn't flag what they change. A commit message you suggest never starts with it.
- **Never read, print or edit `.env` or `.dev.vars` files or secrets.** Use made-up data in fixtures, seeds and tests. Git must never track `.env`, `.env.*` or `.dev.vars*` files (CI fails if it does); name a committed example file `env.example` or `example.dev.vars`.
- **Fix the cause, never the check.** Don't weaken tests, edit lint or test config, add ignore or disable comments, or change shared values to make a check pass. If you can't pass a check honestly, stop and report it.
- **A break-it check fails on its test.** When you break code on purpose to prove a test catches it, write the break so it still compiles. It counts only if `just check-fast` fails on the named test, not on formatting, lint or type checking.
- **Leave only patterns worth copying.** No commented-out code. No comments that explain around a bug instead of fixing it. No "temporary" workarounds. Other agents will copy whatever you leave.
- **Use the paved road.** If the repo already has a way to do something, use it. Don't add a second way. If the existing way doesn't fit, ask.
- **Work only on what you're given, then stop.** That's a whole phase of a `tasks.md`, or specific task IDs. Report when it's done; don't start the next thing.
- **Tick boxes only when you own the phase.** If you were given a whole phase, you're the only session on the feature: mark each task `[X]` as it's done. If you were given specific task IDs, other sessions may be running in parallel: don't edit `tasks.md`. Either way, never edit `ROADMAP.md`; a human updates it.
- **Stop anything you started, and only that.** Dev servers, watchers and background processes are stopped before you finish. Stop them by the process ID you started, never by name (`pkill -f`), because a name match also stops processes the human is running.
- **No new dependencies** unless the task allows them. Name any you add, and why, in your report.
- **Don't edit the harness** (`AGENTS.md`, `CLAUDE.md`, `contracts/`, `.specify/memory/constitution.md`, `.claude/`, the Justfile, `.unslop/`, CI) unless your task explicitly says to.

## Report format

End every task with a report, and save the same report as a file so reviewers can check earlier evidence:

- Spec work: `specs/<feature>/reports/<phase-or-task>.md`, for example `specs/003-faq/reports/phase-2.md` or `specs/003-faq/reports/T007.md`.
- Small tasks without a spec: `docs/reports/<YYYY-MM-DD>-<short-task-name>.md`.

The report file is part of your task's changes, inside the paths you own. The report has these sections:

- **Task:** ID and title (for example `specs/003-faq/tasks.md T007`)
- **Changed:** files, grouped by area
- **Verified by:** commands you ran, plus the evidence that it works for a user. Include every piece of evidence your tasks ask for (timings, screenshots, test output) in full.
- **Not done / deferred:** anything left out, and why
- **New dependencies:** none, or name + reason
- **Ladder suggestions:** mistakes you made or saw that a check or rule could prevent next time
- **Decisions for you:** anything a human must decide
<!-- unslop:end -->
