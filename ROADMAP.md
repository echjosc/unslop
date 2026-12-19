## Done

- scratch.sh: one paved road for scratch files, with no permission prompts
- scratch.sh follow-ups: shellcheck every .sh automatically, lock the allow rules with a test (allow-listed scripts never run their arguments), document the mise ceiling for scratch projects
- tanstack-start-cloudflare follow-ups: ship vitest.config.ts, add the Biome first-run step to the notes, mention the config in the "Vitest isn't installed" message

## Now



## Next

- Tests check Result values instead of output text (the "5 to add" matched "15 to add" finding)
- Lite redesign: keep the verification side (verify skill, FEATURE-MAP), drop planning (Spec Kit, ROADMAP, contracts), give lite its own AGENTS.md overlay, and test that every path AGENTS.md mentions is installed

## Later

- Stop hook: block only done reports (not every turn), and warn if a dev server is still running
- Stacks ship a silencing-comment check for their own tools (biome-ignore, @ts-ignore, @ts-expect-error, eslint-disable)
- Screenshot verify tool (routes at mobile and desktop widths, uses devserver.sh), first for Rondos and TanStack
- Trust ledger: log each task's area, reviewer verdict, my verdict and reverts; summarize by area to decide stage moves
- unslop update: reapply the template and stack to an installed repo using .unslop.json
- Second repo on a different stack (Go or PHP from TDI) to prove the base template is generic
- METHOD.md: add verification as its own rung on the correction ladder
- Check the poteto credits: which ideas come from the talk and which from her written post
- Pin tool versions (Spec Kit especially) instead of "latest"
- Weekly scheduled CI job: scaffold a fresh TanStack Start app with the stack and run check-fast, to catch scaffold drift