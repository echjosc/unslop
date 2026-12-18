---
name: unslop-ladder
description: Turn a review finding or recurring mistake into the strongest practical prevention (make it impossible, a check, a rule) and write it up as a task. Use when a reviewer points out a problem, when the same mistake shows up twice, or when asked to "climb the ladder" on something.
---

# Climb the correction ladder

A review comment written twice is a bug in the harness, not in the code. Your job is to make sure this mistake can't reach review again.

## The ladder, strongest first

1. **Make it impossible.** Change a type, schema, API or structure so the wrong thing can't be written.
2. **Enforce it.** Lint rule, type check, test, CI step, import-boundary rule, or a check in `just check-fast`.
3. **Encode it.** A rule in `AGENTS.md`, a line in a contract in `contracts/`, or a skill.
4. **Review it.** Leave it to human or reviewer-agent review. Only for judgment calls that can't be checked.

## Steps

1. **State the finding precisely.** What was wrong, where, and why it matters. Find two or three real examples in the repo with grep if they exist.
2. **Pick the highest level that's practical.** Prefer level 1 or 2. Go lower only if you can explain why higher isn't feasible (too costly, too many false positives, genuinely a judgment call).
3. **Design the prevention.**
   - For a check: which tool (existing linter rule, custom rule, a small script), what it flags, and what message it prints. The message should tell the next agent how to fix it, not just that it's wrong.
   - For a rule: the exact sentence for `AGENTS.md` or the contract. Short and imperative.
4. **Plan the cleanup.** If existing code violates the new check, list the files. The check lands first (stop the bleeding), then cleanup tasks fix the rest.
5. **Write it up as a task** with owned paths, what to do, and "done when" criteria, ready to paste into `ROADMAP.md` or a Spec Kit task list.

## Don't

- Don't edit `AGENTS.md`, contracts, lint config or CI yourself unless your task says to. Propose the change.
- Don't propose a rule when a check would work. Rules are guidance; agents can skip them.
