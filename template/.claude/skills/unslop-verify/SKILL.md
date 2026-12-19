---
name: unslop-verify
description: Prove a change works the way a user would experience it, and collect evidence. Use before reporting any task as done, and whenever a check passes but you haven't seen the feature actually work.
---

# Verify like a user

Passing checks is necessary, not sufficient. Your job here is to see the change work for real and bring back evidence a reviewer can trust without re-running anything.

## Steps

1. **Find how to reach the feature.** Read `docs/FEATURE-MAP.md`. If the feature you changed isn't in it, add an entry as part of your task (how to reach it, what to click or call, what "working" looks like) and say so in your report.
2. **Use the repo's verification tools first.** Look in `.claude/skills/unslop-verify/bin/` for an existing tool that fits (screenshot a page, call an endpoint, capture a trace). Use it instead of writing a one-off script.
3. **Run the real thing.** Start what the feature runs in (the CLI, the test server, the dev server). For the dev server, always use `.claude/skills/unslop-verify/bin/devserver.sh start`, run from the repo root by exactly that relative path (that's the form allowed without a permission prompt): it runs `just dev` in the background and prints the URL the server is actually on once it answers. Use that URL; never guess the port, and never start `just dev` in the background yourself. (Claude Code ignores the allow rules in `.claude/settings.json` until someone trusts the folder, so in a fresh clone even this asks for permission. If it does, ask the human to trust the folder instead of working around the prompt.) Exercise the change the way a user or caller would: load the page at the relevant widths, submit the form, call the endpoint with realistic input, run the command.
4. **Check the unhappy paths that matter.** Empty input, long content, missing optional data, a failing dependency: whatever the task's acceptance criteria imply.
5. **Collect evidence.** Screenshots (with the URL and viewport), response bodies, command output, measured numbers against any target. Keep it short and specific.
6. **Stop what you started.** Run `.claude/skills/unslop-verify/bin/devserver.sh stop` and check it exits 0: it stops every process the dev server started (SIGTERM, then SIGKILL for anything still running after 10s) and confirms the port is free. If it exits non-zero, something survived SIGKILL: report the processes it names instead of hunting for them yourself. Stop any watchers you started the same way, by PID.

## When the tools are missing

If verifying this kind of change needs a tool that doesn't exist yet, and you had to improvise:

- Don't leave the improvised script lying around.
- In your report, under **Ladder suggestions**, propose a reusable tool for `.claude/skills/unslop-verify/bin/`: what it should do and its inputs and outputs.

## In your report

Under **Verified by**, list what you ran and what you saw, with the evidence. Include everything your tasks ask for (timings, screenshots, test output) in full. "Tests pass" alone is not verification.
