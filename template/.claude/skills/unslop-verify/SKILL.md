---
name: unslop-verify
description: Prove a change works the way a user would experience it, and collect evidence. Use before reporting any task as done, and whenever a check passes but you haven't seen the feature actually work.
---

# Verify like a user

Passing checks is necessary, not sufficient. Your job here is to see the change work for real and bring back evidence a reviewer can trust without re-running anything.

## Steps

1. **Find how to reach the feature.** Read `docs/FEATURE-MAP.md`. If the feature you changed isn't in it, add an entry as part of your task (how to reach it, what to click or call, what "working" looks like) and say so in your report.
2. **Use the repo's verification tools first.** Look in `.claude/skills/unslop-verify/bin/` for an existing tool that fits (screenshot a page, call an endpoint, capture a trace). Use it instead of writing a one-off script.
3. **Run the real thing.** Start what the feature runs in (the CLI, the test server, the dev server). For the dev server, always use `.claude/skills/unslop-verify/bin/devserver.sh start`, run from the repo root by exactly that relative path (that's the form allowed without a permission prompt): it runs `just dev` in the background and prints the URL the server is actually on once it answers. Run it as a command on its own, never inside `$(...)`, `&&`, a pipe or a loop: the allow rule matches only the exact command. Use that URL; never guess the port, and never start `just dev` in the background yourself. (Claude Code ignores the allow rules in `.claude/settings.json` until someone trusts the folder, so in a fresh clone even this asks for permission. If it does, ask the human to trust the folder instead of working around the prompt.) Exercise the change the way a user or caller would: load the page at the relevant widths, submit the form, call the endpoint with realistic input, run the command. **Any UI change is verified with `.claude/skills/unslop-verify/bin/browser.sh run --url <that URL> <scenario.json>`**, run the same way, as a command on its own: it checks the page at phone and desktop widths and saves the evidence. Screenshots you took another way don't count. Prove what the change claims with `expect` steps (an element is there or absent, an attribute value, text, a size), and carry values like a link from one page to the next with `read` and `{{name}}`, rather than reading `page.txt`, measuring screenshots or fetching pages with `curl`. Its scenario format is in `bin/README.md`.
   **Scratch files** (sample input, a throwaway project, captured output) go through `.claude/skills/unslop-verify/bin/scratch.sh`, run from the repo root by exactly that relative path, never through `mkdir`, `rm` or `/tmp`. `scratch.sh new <name>` creates `.tmp/scratch/<name>/` and prints its path; `scratch.sh clean <name>` deletes it. Git never shows these folders (scratch.sh lists them in the repo's `info/exclude`), so they don't trip the Stop hook. To run something in one, use a subshell, `( cd .tmp/scratch/<name> && <command> )`: a bare `cd` stays in effect for your later commands, and the relative path to `scratch.sh` stops working. When a scratch folder holds a separate project with its own tools (for example a scaffolded app), prefix its mise commands with `MISE_CEILING_PATHS=<repo>/.tmp/scratch` so mise doesn't read the repo's own `mise.toml`. Leave Claude Code's own scratchpad (the session folder it names in its instructions) alone: it isn't yours to delete.
4. **Check the unhappy paths that matter.** Empty input, long content, missing optional data, a failing dependency: whatever the task's acceptance criteria imply.
5. **Run break-it checks so the test is what fails.** Write each break so it still compiles, run `just check-fast`, and confirm it fails on the test named for that break, not on formatting, lint or type checking. Break by changing a value or condition, not by deleting code: deletions often leave an unused variable or import, which fails to compile in Go and fails lint elsewhere. Record the failing test, then edit the code back.
6. **Collect evidence.** Screenshots (with the URL and viewport), response bodies, command output, measured numbers against any target. Keep it short and specific. For a `browser.sh` run, give the run id and the PNG hashes it printed (`<viewport>/<name>.png sha256:...`), exactly as printed.
7. **Stop what you started.** Run `.claude/skills/unslop-verify/bin/devserver.sh stop` and check it exits 0: it stops every process the dev server started (SIGTERM, then SIGKILL for anything still running after 10s) and confirms the port is free. If it exits non-zero, something survived SIGKILL: report the processes it names instead of hunting for them yourself. Stop any watchers you started the same way, by PID. Delete your scratch folders with `.claude/skills/unslop-verify/bin/scratch.sh clean <name>` (or `clean --all`).

## When the tools are missing

If verifying this kind of change needs a tool that doesn't exist yet, and you had to improvise:

- Don't leave the improvised script lying around.
- In your report, under **Ladder suggestions**, propose a reusable tool for `.claude/skills/unslop-verify/bin/`: what it should do and its inputs and outputs.

## In your report

Under **Verified by**, list what you ran and what you saw, with the evidence. For a UI change that includes the `browser.sh` run id and its PNG hashes; the reviewer runs `browser.sh show <run-id>` and compares them. Include everything your tasks ask for (timings, screenshots, test output) in full. "Tests pass" alone is not verification.
