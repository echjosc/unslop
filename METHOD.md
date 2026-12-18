# The unslop method

> If your inner coding loop produces slop, automating that loop just produces more slop.
> (Lauren Tan, "All Code Is Slop (Except Mine)")

Coding agents are fast. Speed is not the problem. The problem is that an agent will happily produce code that looks finished, passes a glance, and is wrong, and then the next agent copies it. Running more agents makes that worse, not better.

unslop is a way of working that fixes the loop first and scales it second. It has five ideas.

## 1. Trust first, then parallel

Don't start with ten agents. Start with one, and watch it. You earn the right to run more agents by building the things that make their output trustworthy: checks, verification, and rules learned from real mistakes.

| Stage | What you do | Move on when |
|---|---|---|
| 1. Watch | One agent session at a time. You read everything. | `just check` exists and catches the mistakes you keep seeing. |
| 2. Parallel | Two to four sessions on independent tasks, each in its own worktree. You review every diff before merging. | Most reviews end in "approve", and recurring problems have been pushed into checks. |
| 3. Agents open PRs | Agents push their own branches and open PRs. A reviewer agent comments first. You approve and merge. | Reverts are rare, and your review comments are about judgment, not mistakes. |
| 4. Auto-merge | Agents merge low-risk changes behind strong checks. You review what landed. | You trust it, area by area. Never everywhere at once. |

Most repos should spend weeks at stages 1 and 2. That's normal. Skipping ahead just multiplies garbage pull requests.

## 2. Verification is the job

"The tests pass" is not the same as "it works". An agent that can't check its own work turns you into the verification step: copying screenshots, pasting console errors, describing what you see.

So agents verify their work the way a user would experience it:

- **Run the real thing.** Start the app, load the page, call the endpoint, run the CLI. Read the actual output.
- **Produce evidence.** A screenshot, a trace, a response body, a measured number. Put it in the report.
- **Make verification reproducible.** Don't let agents write a fresh throwaway script every time; scripts drift. Put verification tools in `.claude/skills/unslop-verify/bin/` and improve them over time.
- **Keep a feature map.** `docs/FEATURE-MAP.md` says how to reach each feature: URLs, commands, buttons, test accounts. Without it, an agent can't turn "the footer looks wrong on mobile" into something it can check.
- **Maintain it like infrastructure.** Verification tools rot. When one breaks, fixing it is real work, not a distraction.

Verification proves a feature works. It doesn't prove the code is good or fast. Those need their own checks.

## 3. Climb the correction ladder

When you find a problem in an agent's work, you can fix it at five levels. Higher is stronger:

1. **Make it impossible.** Change the structure so the mistake can't be written: a type, a schema, an API that has no wrong way to call it.
2. **Enforce it.** A lint rule, a type check, a test, a CI step, an import-boundary rule. The agent can't finish while it's failing.
3. **Encode it.** A rule in `AGENTS.md`, a contract, a skill. Guidance agents usually follow, but can skip.
4. **Review it.** A human or reviewer agent catches it in a PR.
5. **Hope.** Nobody wrote it down.

Every review finding should move up the ladder. **A review comment you've written twice is a bug in your harness, not in the code.** Your first move for a recurring problem is a lint rule or a check: stop the bleeding, then have agents clean up the existing cases.

The `unslop-ladder` skill does this: give it a finding, and it proposes the highest level that's practical and writes the task.

## 4. The repo is memory

Agents copy whatever is in the repo, including the workarounds. Treat every file as an example someone will follow.

- **Only leave patterns you'd be happy to see copied.** No commented-out code. No comments that explain around a bug instead of fixing it. No "temporary" hacks.
- **One paved road per pattern.** One way to fetch data, one way to style a component, one way to handle errors. If there are two, agents will pick randomly and invent a third.
- **Enforce boundaries mechanically.** If code in one area must never import from another, make that a lint rule, not a sentence in a doc.
- **Appoint a gardener.** Someone (or the `unslop-garden` skill, run regularly) looks for anti-patterns creeping in and pushes them up the ladder.

## 5. Small, owned, specified work

Parallel work only works if tasks don't collide.

- **Plan features before building.** Use Spec Kit: `/speckit-specify` → `/speckit-plan` → `/speckit-tasks`. You review and edit the spec. That's where your judgment goes.
- **Know when to skip planning.** A change that's one small task (a typo, a one-file bug fix, a dependency bump, a config tweak) goes straight to an agent under the normal rules. Anything with new behavior, more than one task, or work you might run in parallel starts with `/speckit-specify`.
- **Every task owns its files.** Spec Kit marks a task `[P]` when it touches different files from the others. Only `[P]` tasks run in parallel.
- **Shared foundations go first and alone.** Anything other tasks depend on (a shared schema, a config change, a rename) runs before the parallel batch, by itself.
- **One task, one branch, one PR.** Small PRs are reviewable. Huge PRs get rubber-stamped.

## The loop

```
 ROADMAP.md: pick the next feature
      │
 /speckit-specify → /speckit-plan → /speckit-tasks      you review the spec
      │
 run tasks: [P] tasks in parallel sessions, others in order
      │
 each session:  build → just check-fast (Stop hook) → verify with evidence → report
      │
 PR → CI (just check) → reviewer agent → you review → merge
      │
 every finding climbs the ladder: check > rule > comment
```

## Roles

- **You (head chef):** decide what gets built, approve specs, review and merge, and own the ladder. You stay responsible for what ships.
- **Agents (line cooks):** each works one task at its own station (worktree), follows the contract, verifies its own work, and reports honestly.
- **Reviewer agent:** fresh eyes on every diff, checking it against the spec, the contracts and `AGENTS.md`. Read-only.
- **Gardener:** periodic sweep for drift and anti-patterns.

## Credit

The ideas here (trust before parallel, verification as the key skill, the correction ladder, the repo as memory, the kitchen analogy) come from Lauren Tan ([poteto](https://github.com/poteto)), especially her talk "All Code Is Slop (Except Mine)". unslop is one person's attempt to turn them into a reusable starting point. Any mistakes in the translation are mine, not hers.
