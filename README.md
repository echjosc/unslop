# unslop

A harness and a method for working with coding agents without drowning in slop.

> If your inner coding loop produces slop, automating that loop just produces more slop.

unslop fixes the loop first: agents work under clear rules, can't finish while checks fail, verify their work the way a user would, and every mistake you catch in review gets pushed into a check so it can't come back. Then you scale: more agents, in parallel, on small owned tasks.

The method is in [METHOD.md](METHOD.md).

## What "harness" means here

A coding agent is a model plus a harness: everything around the model that shapes what it does. Claude Code is a harness. unslop is the layer you add on top, per repo:

- **Rules:** `AGENTS.md`, contracts, a Spec Kit constitution
- **Gates:** a command contract (`just setup / dev / reset / fix / test / check-fast / check`) and a Stop hook that won't let an agent finish while `check-fast` fails
- **Guardrails:** permissions that block git history rewrites, pushes and secret files
- **Skills:** verify like a user, climb the correction ladder, garden the repo
- **A reviewer agent:** read-only fresh eyes on every diff
- **Planning:** Spec Kit for spec → plan → tasks

## Install

unslop is a single binary with the harness built in.

```bash
mise use -g github:echjosc/unslop               # recommended
go install github.com/echjosc/unslop/cmd/unslop@latest
```

Or download the archive for your platform from [Releases](https://github.com/echjosc/unslop/releases). On macOS, a binary downloaded through a browser is blocked until you allow it: run `xattr -d com.apple.quarantine unslop`, or install with mise instead.

The repos you install into need [mise](https://mise.jdx.dev): it installs everything else (just, jq, uv, Spec Kit). The Justfile needs just 1.43.0 or later; the `mise.toml` unslop writes installs the latest.

## Use

```bash
cd ~/code/my-project
unslop init --dry-run       # see what would change
unslop init                 # add the harness, install tools, set up Spec Kit
unslop init --no-speckit    # harness only, for tiny repos
unslop init --lite          # only AGENTS.md, CLAUDE.md, the Justfile and its recipes, the Stop hook, devserver.sh and scratch.sh (no Spec Kit)
unslop init --stack tanstack-start-cloudflare   # working recipes instead of placeholders
unslop update --dry-run     # see what upgrading the harness to this version would change
unslop update               # upgrade it
unslop version
unslop --help
```

`unslop init` never overwrites. If a file already exists and differs, it writes `<file>.unslop-new` next to it for you to merge. It runs `mise install` only when it created `mise.toml` itself; if your repo already had one, merge it and run `just setup`. It records the installed version in `.unslop.json`. In a repo that already has `.unslop.json`, it stops and points you to `unslop update`.

`--lite` installs only `AGENTS.md`, `CLAUDE.md`, the `Justfile`, `.unslop/recipes.just`, the Stop hook, `devserver.sh`, `scratch.sh`, `browser.sh` and `.claude/settings.json` (guardrail permissions plus the hook), and implies `--no-speckit`. `--stack <name>` writes a `.unslop/recipes.just` whose recipes already work for that stack, plus any other files the stack provides, and records the stack in `.unslop.json`. Today the only stack is `tanstack-start-cloudflare` (TanStack Start on Cloudflare Workers with pnpm), which also adds Node and pnpm to `mise.toml`. Both flags work with each other and with `--dry-run`.

Then:

1. Fill in "What this repo is" in `AGENTS.md`.
2. Implement the seven recipes. They come from `.unslop/recipes.just`, which unslop manages, and fail loudly until you define each one in the `Justfile`: a recipe there replaces unslop's. See [stacks/](stacks/) for Astro, frontend, Go and PHP starting points. Skip this if you used `--stack`.
3. `just setup && just check`
4. Break something on purpose and make sure `just check-fast` catches it.

`unslop update` upgrades the harness in a repo `unslop init` set up, keeping the stack, lite and Spec Kit settings recorded in `.unslop.json`. It replaces unslop's own files, merges unslop's entries into `.claude/settings.json` and `mise.toml` (and sets the unslop pin to the running version), rewrites only the block between the `unslop:start` and `unslop:end` markers in `AGENTS.md`, and replaces files like `ROADMAP.md` or the CI workflow only while you haven't edited them. If you edited one of unslop's own files, it changes nothing, writes the new version to `<file>.unslop-new` and exits 1; `--force` replaces your edits instead. It refuses to run when a file it would write has uncommitted changes, so `git diff` afterwards is exactly the update. A repo installed by v0.3.0 or earlier, whose `.unslop.json` has no file hashes, is migrated once: files are compared with what those releases installed, `AGENTS.md` gets the markers with your text moved outside them, and the `Justfile` becomes the importing one, keeping only recipes and variables that differ from unslop's. `--dry-run` prints both migrated files. The full design is in [docs/update.md](docs/update.md).

## What gets installed

```
AGENTS.md                         rules every agent follows; unslop's sit between markers, yours go outside them
CLAUDE.md                         points Claude Code at AGENTS.md
ROADMAP.md                        Now / Next / Later / Done
Justfile                          the command contract: imports unslop's recipes, and yours override them
.unslop/recipes.just              unslop's recipes (placeholders, or the stack's); don't edit, override in the Justfile
mise.toml                         just, jq, uv, and unslop pinned to the version that ran init
contracts/README.md               where building-block contracts go
docs/FEATURE-MAP.md               how to reach and verify each feature
.claude/settings.json             permissions + Stop hook
.claude/hooks/check-on-stop.sh    blocks finishing while check-fast fails (max 3 tries)
.claude/agents/unslop-reviewer.md read-only reviewer agent
.claude/skills/unslop-verify/     verify like a user; reusable tools in bin/
.claude/skills/unslop-verify/bin/devserver.sh  start, find and stop the dev server (`just dev`)
.claude/skills/unslop-verify/bin/scratch.sh    create and delete scratch folders in .tmp/scratch/ (kept out of git)
.claude/skills/unslop-verify/bin/browser.sh    check pages in headless Chrome at phone and desktop widths, keep the evidence
.claude/skills/unslop-ladder/     turn a finding into a check or rule
.claude/skills/unslop-garden/     sweep for patterns agents shouldn't copy
.github/workflows/check.yml       CI runs `just check`
```

Spec Kit is set up by default: it adds `.specify/` and its `/speckit-*` skills, and unslop sets the constitution to point at your `AGENTS.md`, so there's one set of rules, not two. If Spec Kit can't be found, `init` skips that step and tells you; run `just setup` (mise installs it), then `specify init --here --integration claude`, commit, and run `unslop update` to install the constitution.

## The loop

1. Pick the next feature from `ROADMAP.md`.
2. Plan it: `/speckit-specify`, `/speckit-plan`, `/speckit-tasks`. You review the spec. (Skip this for a change that's a single small task, like a typo or one-file fix.)
3. Run tasks. `[P]` tasks can run in parallel, each in its own worktree (a tool like Claude Squad helps). Everything else runs in order.
4. Each agent builds, passes `check-fast`, verifies with evidence, and reports, saving the report in the repo (`specs/<feature>/reports/`, or `docs/reports/` for a small task) so the reviewer can check its evidence.
5. PR → CI → `unslop-reviewer` → you review → merge.
6. Every recurring finding climbs the ladder: a check beats a rule, and a rule beats a review comment.

### Secret files

Git must never track `.env`, `.env.*` or `.dev.vars*` files. CI fails if it does, and the Stop hook warns. Agents can't read them either. Name an example file you want to commit `env.example` or `example.dev.vars`.

### Owner commits

Agents follow rules you don't have to, like never editing `ROADMAP.md` or the harness. When you commit a change yourself, start the message with `owner:` (for example `owner: update roadmap`). `unslop-reviewer` treats those commits as your decisions and doesn't flag them as rule violations.

## Developing unslop

```bash
just setup        # tools, plus .claude/ pointed at template/.claude/
just dev          # dry run of `unslop init` against .tmp/try
just check        # gofmt, vet, all tests (incl. real hook and Spec Kit), shellcheck, release config, build
just snapshot     # build release archives locally into dist/
```

The harness the binary ships lives in `template/` and is embedded at build time. `just setup` makes `.claude/` point at it, so this repo runs on its own harness. Rules for working on this repo are in [AGENTS.md](AGENTS.md).

### Releasing

```bash
git tag v0.2.0 && git push --tags
```

The release workflow runs `just check`, then GoReleaser builds macOS and Linux binaries (amd64 and arm64) and publishes them to a GitHub Release with checksums.

## Credit

The ideas come from Lauren Tan ([poteto](https://github.com/poteto)), especially her talk "All Code Is Slop (Except Mine)": trust before parallel, verification as the key skill, the correction ladder, and the repo as memory. unslop is an independent attempt to turn them into a reusable starting point and isn't affiliated with her or her employer. Planning uses GitHub's [Spec Kit](https://github.com/github/spec-kit).

## License

MIT
