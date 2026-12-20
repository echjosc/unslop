# `unslop update` (design)

Status: decisions recorded (see Decisions); phases 1 to 5 built, phase 6 not yet.

`unslop update` upgrades the harness in a repo that already has unslop installed. Today the only way to upgrade is to re-run `unslop init`, which writes `<file>.unslop-new` for every file that differs, edited or not. Since `mise.toml` pins unslop, every release means hand-merging every harness file in every repo.

The fix: not every file is owned the same way. Record what unslop wrote, so update knows which differences are the project's and which are just an older release.

## What the tripmates install actually looks like

Measured against the v0.2.0 tag (tripmates was installed with v0.2.0 and `--stack tanstack-start-cloudflare`, and has no uncommitted changes):

| File | State | What changed |
|---|---|---|
| hook, reviewer, three skills, `bin/README.md`, `devserver.sh`, `scratch.sh`, `check.yml`, `CLAUDE.md`, `contracts/README.md`, `vitest.config.ts`, constitution | unedited | the constitution differs only in its dates |
| `AGENTS.md` | edited | project description replaces the placeholder; one bullet added inside "How work flows"; a new "TanStack skills" section between unslop's sections; final newline dropped |
| `Justfile` | edited | `pnpm wrangler types` in setup and the `[ -d migrations ]` guard. Both later went upstream, so these recipe bodies now equal the current stack's. Only a doc comment differs. |
| `.claude/settings.json` | edited | denies `just dev`, `.dev.vars`, `.dev.vars.*`. All three later went upstream; the only remaining difference from the current template is the missing `browser.sh` allow rule. |
| `mise.toml` | **unedited** | It matches the v0.2.0 stack file exactly; the brief listing it as edited was wrong (decision 10). v0.2.0 had no unslop pin, so update has to add one. |
| `ROADMAP.md`, `docs/FEATURE-MAP.md` | edited | project content, as intended |

Two lessons the design has to absorb:

1. **Edits converge.** Most of tripmates' "local edits" are fixes that went upstream afterward. A file or recipe that now equals the new upstream version isn't a conflict.
2. **Trailing newlines drift.** Three files lost their final newline (an editor or agent). Hashes and comparisons must not treat that as an edit.

## Classification

Every file `init` installs (template plus stack) gets exactly one class. The table lives in Go next to the installer, and a test fails if a template or stack file has no class, so a new file can't ship unclassified.

### 1. Owned by unslop: update replaces

| File |
|---|
| `.claude/hooks/check-on-stop.sh` |
| `.claude/agents/unslop-reviewer.md` |
| `.claude/skills/unslop-verify/**` (SKILL.md, `bin/README.md`, `devserver.sh`, `scratch.sh`, `browser.sh`) |
| `.claude/skills/unslop-ladder/SKILL.md`, `.claude/skills/unslop-garden/SKILL.md` |
| `.unslop/recipes.just` (new, see Justfile) |
| `.specify/memory/constitution.md` (special: see below) |

A local edit is drift: update stops and reports a conflict (see Conflicts). A project that wants different behavior adds its own file (its own agent, its own skill) instead of editing unslop's.

The constitution is rendered with dates. Update keeps the `Ratified` date from the current file, and sets `Last Amended` to today only if the text changed. With unchanged text the rendered file is byte-identical, so it reports `same`.

### 2. Seeded: the project's after the first edit

| File |
|---|
| `ROADMAP.md`, `docs/FEATURE-MAP.md`, `contracts/README.md`, `CLAUDE.md` |
| `.github/workflows/check.yml` |
| stack extras such as `vitest.config.ts` |

**Challenge to the brief:** "update never touches them" is right once the project has edited the file, but too strict for a file nobody touched. Recommended rule: if the file still matches the hash unslop recorded when it wrote it, update replaces it like an owned file. Once it differs, it's the project's for good: update never writes it again, and prints an info line when unslop's version changed.

This is why CI belongs here rather than in class 1. The workflow's own comment tells projects to pin actions to commit SHAs, and projects add services and secrets, so an edited `check.yml` is the normal case, not drift. Untouched workflows (tripmates') still get the secret-file check and later fixes.

`CLAUDE.md` is seeded rather than owned because projects legitimately add Claude-only notes. Update warns if it no longer contains `@AGENTS.md`.

### 3. Shared: split so the two never edit the same lines

**AGENTS.md: a marked block.**

```md
# AGENTS.md

## What this repo is

<!-- Replace with 2–3 sentences: ... -->

<!-- unslop:start (managed by `unslop update`; put this repo's rules outside this block) -->
This repo follows the unslop method ...
## How work flows
...
## Report format
...
<!-- unslop:end -->
```

- Update rewrites only the lines between the markers. Everything outside belongs to the project.
- "What this repo is" moves above the block, because it's the project's text. Today it sits inside unslop's text, which is exactly what made tripmates' edit collide.
- Project rules, including extra bullets for unslop's sections, go after the block under the project's own headings.
- The recorded hash covers the block only. An edit inside the block is drift, like an owned file.
- Missing, duplicated or out-of-order markers mean a conflict.

**Justfile: the project imports a file unslop manages.**

Verified with just 1.59 in a scratch spike: with both `allow-duplicate` settings, top-level recipes and variables override imported ones, and `[default]` works from inside an import.

`.unslop/recipes.just` (owned, replaced by update):

```just
# Managed by `unslop update`. Don't edit: override a recipe by defining it in the Justfile.
d1_binding := "DB"                 # stack variables, overridable

[default]
[private]
default:
    @just --list

setup: _unslop-setup
check-fast: _unslop-check-fast
# ...one line like these per recipe in the contract

# The bodies live under private names, so a project override can still run unslop's version.
[private]
_unslop-setup:
    ...                             # stack: working recipes; no stack: the loud `_todo` placeholders
[private]
_unslop-check-fast:
    ...
```

`Justfile` (seeded, the project's):

```just
# The unslop command contract. Recipes come from .unslop/recipes.just, which `unslop update` manages.
# To change one, define a recipe with the same name below: yours wins. Add this repo's own recipes here too.
set allow-duplicate-recipes
set allow-duplicate-variables
import '.unslop/recipes.just'
```

- **Overriding:** define a recipe with the same name, and it replaces unslop's whole (decision 7). Update warns when the project overrides a recipe whose unslop version changed, naming both, so a fix like `vite build` in check-fast isn't silently lost.
- **Adding steps to unslop's recipe:** every contract recipe's body lives in `recipes.just` under a private name, `_unslop-<recipe>`, and the public recipe only depends on it. An override that wants unslop's steps plus its own depends on the private recipe, so it keeps getting unslop's fixes instead of a stale copy:

  ```just
  # In the project's Justfile, below the import
  check-fast: _unslop-check-fast
      pnpm lint:css
  ```

  An override that doesn't depend on `_unslop-<recipe>` replaces unslop's steps entirely. `just _unslop-check-fast` also runs unslop's version on its own.
- **No-stack repos work the same way.** The five `_todo` placeholders live in `recipes.just`, in the `_unslop-<recipe>` bodies. Implementing a recipe means defining it in the Justfile; anything still unimplemented falls through to the loud placeholder. Today the Stop hook detects placeholders by looking for `_todo` in `just --show check-fast`, which would only show the dependency, so phase 2 makes that detection follow it.
- **Minimum just version.** `[default]` and override-by-import need a recent just. Phase 2 finds the version that added `[default]` and records it in the stack notes. `mise.toml` installs `just = "latest"`, so new repos are fine.

**`.claude/settings.json`: merge by entry.** unslop owns the entries in its template, as strings:

- every rule in `permissions.allow` and `permissions.deny`
- the Stop hook entry, identified by its command

`.unslop.json` records the entries unslop wrote. Update then:

- adds new entries that are missing, at the end of their array
- removes entries unslop used to ship and no longer does
- leaves every other key and entry alone
- records entries the project added that unslop now also ships as unslop's (tripmates' three deny rules)

Go's `encoding/json` reorders map keys, so the merge decodes and re-encodes through an ordered token walk (small, no dependency), with 2-space indent like the template. The project's keys keep their order. Only whitespace normalizes, once.

**`mise.toml`: merge by key in `[tools]`.** unslop owns the keys it writes: `just`, `jq`, `uv`, `pipx:specify-cli` (only with Spec Kit, which replaces today's "remove if you used `--no-speckit`" comment), `github:echjosc/unslop`, plus the stack's (`node`, `pnpm`).

- It adds a missing owned key with unslop's value.
- It removes a key unslop dropped, but only if the value is still the one unslop wrote.
- It never changes a value the project set. The template tells projects to pin exact versions, so `just = "1.59.0"` is the project's choice.
- The one exception is `github:echjosc/unslop`: update always sets it to the version that's running. The pin, the harness on disk and `.unslop.json` then always agree.

The editor is line-based on `[tools]` (`key = value  # comment`). A file it can't read that way (no `[tools]`, inline tables, a key defined twice) is a conflict. A lite install has no `mise.toml`, and update doesn't add one.

## State: `.unslop.json`

Committed, at the repo root as today, so every clone and teammate has it. It extends the current file; new fields only.

```json
{
  "version": "0.4.0",
  "speckit": true,
  "lite": false,
  "stack": "tanstack-start-cloudflare",
  "files": {
    ".claude/hooks/check-on-stop.sh": "sha256:…",
    ".unslop/recipes.just": "sha256:…",
    "AGENTS.md#unslop": "sha256:…",
    "ROADMAP.md": "sha256:…"
  },
  "settings": {
    "permissions.allow": ["Bash(just:*)", "…"],
    "permissions.deny": ["Bash(git commit:*)", "…"],
    "hooks.Stop": ["\"$CLAUDE_PROJECT_DIR\"/.claude/hooks/check-on-stop.sh"]
  },
  "mise": { "just": "latest", "jq": "latest", "github:echjosc/unslop": "0.4.0" }
}
```

- A `files` hash is of what unslop wrote, after normalizing: CRLF becomes LF, and the end of the file becomes exactly one newline.
- **No full copies of old files are needed.** Update never does a line-level 3-way merge. For owned and seeded files it only needs one question answered: "is the file still what unslop wrote?" The hash answers it. For settings and mise, the recorded entries are the merge base. Full old content is needed only for legacy repos (below), and that's embedded in the binary, not stored in repos.
- A repo whose `.unslop.json` has no `files` key is a legacy install.

## How update decides, per file

`base` is the recorded hash or entries. `local` is what's on disk now. `new` is what this binary would write for the recorded stack, lite and Spec Kit settings.

| Situation | Owned / AGENTS block | Seeded |
|---|---|---|
| local missing | `add` | `add` if unslop never wrote it, otherwise `keep` (the project deleted it) |
| local == new | `same` (record new hash) | `same` |
| local == base, new differs | `replace` | `replace` |
| local != base, local != new | **`conflict`** | `keep`, plus "unslop's version changed" if new != base |
| unslop no longer ships it | `remove` if local == base, otherwise `conflict` | left alone, dropped from the record |

"local == new" coming before the conflict check is what makes converged edits clean.

## Conflicts

Update is all-or-nothing for harness files. If any owned file or block conflicts, update changes no harness file and no `.unslop.json`. It writes `<file>.unslop-new` for each conflict (today's convention, so `git diff --no-index` and editors work on it) and exits 1. A half-upgraded harness, with a new hook next to an old skill, is worse than none.

```
  conflict .claude/skills/unslop-verify/SKILL.md
           edited since unslop 0.3.0 wrote it; the new version is in SKILL.md.unslop-new
           compare: git diff --no-index .claude/skills/unslop-verify/SKILL.md{,.unslop-new}
           then either move your change into a file of your own and rerun, or rerun with --force to replace it
```

- `--force` replaces conflicting owned files and blocks with the new version. It never touches seeded files or project entries.
- **Clean tree first.** Without `--dry-run`, update refuses if any path it would write has uncommitted changes. Afterwards `git diff` is exactly what update did, and `git checkout` undoes it. It also refuses outside a git repo.
- **No downgrades.** It refuses if `.unslop.json` records a newer version than the binary. A dev build may update; it records `dev` and warns, as init does today.
- Leftover `*.unslop-new` files from earlier runs are listed as a warning.

## `--dry-run` output

Same look as init: labels padded, colors through `Styles`, plain when piped. Grouped so what needs a human comes last:

```
unslop: update dry run for /path/to/repo (nothing will be written)
        0.2.0 -> 0.4.0, stack tanstack-start-cloudflare, Spec Kit

  replace  .claude/hooks/check-on-stop.sh
  replace  .claude/skills/unslop-verify/SKILL.md
  add      .claude/skills/unslop-verify/bin/browser.sh
  add      .unslop/recipes.just
  replace  .github/workflows/check.yml           (unedited since install)
  same     .specify/memory/constitution.md
  merge    .claude/settings.json                 + allow browser.sh; 3 of your entries are now unslop's
  merge    mise.toml                             + "github:echjosc/unslop" = "0.4.0"
  keep     ROADMAP.md                            (yours)
  keep     docs/FEATURE-MAP.md                   (yours)

  migrate  AGENTS.md    one-time: your text moves outside the unslop block (full result below)
  migrate  Justfile     one-time: all 5 recipes now come from .unslop/recipes.just; no overrides kept

unslop: 6 to replace or add, 2 to merge, 2 one-time migrations, 2 yours, 0 conflicts
  Review the migrations below, then run: unslop update
  Afterwards: just setup && just check, then commit, for example: owner: unslop update 0.2.0 -> 0.4.0
```

For a migration, the dry run prints the full proposed file. For a merge, it prints each entry added or removed.

## Legacy repos (v0.1.0 to v0.3.0)

These have no hashes and no markers. The migration runs once, inside `unslop update`, when `.unslop.json` has no `files` key.

**Embed old content, not just hashes, and freeze it.** The set of legacy releases is closed: from the release that ships this, init records hashes, so no later release needs a table. A script generates the table once from the five tags (`git show vX:template/...`, `stacks/...`, `install-assets/constitution.md`). It's committed under `install-assets/legacy/` as content-addressed files plus an index (release, stack, path, hash). Total is tens of KB.

Hashes alone are enough for owned and seeded files. AGENTS.md, the Justfile, settings and mise need the old content to work out what the project added.

**Match against every legacy version, not only the recorded one.** People ran init more than once and merged `.unslop-new` files by hand. A file counts as unedited if it matches any legacy release's version of that path (stack-aware). That builds the `base` for the decision table, and the rest of update runs normally.

Per shared file:

- **AGENTS.md:** pick the legacy version closest to local (fewest differing lines) and diff them line by line (small LCS, no dependency).
  - A replaced placeholder becomes the project's "What this repo is".
  - A line added inside an unslop section goes after the block, under `## <section> in this repo`.
  - A section the project added goes after the block, in its original order.
  - A change to or deletion of unslop's own lines can't be expressed outside the block, so it's a conflict: the proposed file goes to `AGENTS.md.unslop-new` with those lines listed.
- **Justfile:** split into variables and recipes with a line parser that covers what unslop has shipped (attributes, doc comments, header, indented body).
  - A recipe or variable equal to the legacy base **or to the new upstream** (by body, ignoring its doc comment) is dropped, because the import now provides it.
  - Anything else is kept in the new Justfile as an override, and listed.
  - Anything the parser doesn't recognize (modules, multi-line expressions) makes the Justfile a conflict.
- **settings.json / mise.toml:** the legacy file's entries become the recorded base, then the normal entry merge runs.

**Expected result for tripmates** (every case checked by hand above):

- AGENTS.md migrates cleanly: the description goes above the block, and the bullet and "TanStack skills" go after it.
- The Justfile becomes the header plus the import, with no overrides. Its setup and `_migrate-local` edits now equal upstream; check-fast and check were never edited.
- settings.json gains the `browser.sh` allow, and its three deny rules become unslop's.
- mise.toml gains the unslop pin.
- Every unedited owned and seeded file is replaced or `same`. ROADMAP and FEATURE-MAP are `keep`.
- Expect zero conflicts.

Caveat: tripmates then gets the current check-fast, which adds `vite build` and fails when there are no test files. If its `just check` fails after update, that's a real upgrade finding, not a migration bug.

## How init and update share code

Both run in one package (`internal/install`) as plan, then apply:

1. **Plan:** for each classified path, compute `new` (template + stack, rendered: pin, constitution dates), read `local`, look up `base`. A per-class handler returns an action (`add`, `same`, `replace`, `merge`, `keep`, `remove`, `conflict`, `migrate`) with the content to write and the lines to print.
2. **Apply:** if any conflict, write only the `.unslop-new` files. Otherwise write everything, then `.unslop.json`.

Init is the same plan with no base:

- A missing file is `add`, and an identical one is `same` (adopted: its hash is recorded).
- A different file is today's `.unslop-new` behavior, because init still never overwrites.
- On a repo that already has `.unslop.json`, init stops and says to run `unslop update`, instead of producing a pile of `.unslop-new` files. That's a behavior change; see decisions.

Proposed files: `classes.go` (the table and its test), `state.go` (`.unslop.json`, hashing), `plan.go`, `agents.go` (block and legacy split), `justfile.go`, `settings.go`, `mise.go`, `legacy.go`. `Run` keeps its signature. `Update` is a sibling, and `cmd/unslop` adds `update [dir]` with `--dry-run` and `--force` only.

Update doesn't run `mise install` or `specify init`. If `mise.toml` or `.unslop/recipes.just` changed, it says to run `just setup`, consistent with init leaving an existing `mise.toml` to its owner.

## What init writes from now on

- `AGENTS.md` with "What this repo is" above the markers, and unslop's text inside them.
- `Justfile` as the short importing file, plus `.unslop/recipes.just` (lite installs get both).
- `mise.toml` without the `specify-cli` line under `--no-speckit`.
- `.unslop.json` with `files`, `settings` and `mise`.

## Phases

Each phase ends with `just check` green and a Go test for its new behavior.

1. **Classes and state.**
   - Add the class table, with a test that every template and stack file is classified.
   - Add normalized hashing.
   - Init records `files`, `settings` and `mise` in `.unslop.json`.
     `files` holds the owned and seeded files init added or found identical, and the constitution when init installed it or found it current. AGENTS.md and the Justfile get no hash until phase 2 gives them a block and `recipes.just`. `settings` and `mise` are recorded only when init added that file or found it identical, since otherwise unslop wrote none of its entries.
   - No template changes yet; init's visible output is unchanged.
2. **New template layout.**
   - AGENTS.md markers; `Justfile` plus `.unslop/recipes.just` (base placeholders and the tanstack stack); `liteFiles` gains `recipes.just`.
   - Find the minimum just version that runs it.
   - Update README, `stacks/README.md` and the stack notes.
   - Test: a fresh init passes the Stop hook's placeholder detection through the import.
3. **`unslop update` for current-format repos.**
   - Plan and apply, the decision table, the settings and mise merges, conflicts, `--force`, the clean-tree gate, no downgrades, and the dry-run output.
   - Tests install from a synthetic "old" template FS, edit, then update with a "new" one: replace, converged edit, drift conflict, seeded keep, removed file, merged entries, idempotent second run (all `same`).
   - Manual: init and update in `.tmp/` per AGENTS.md "How to verify".
4. **Legacy migration.**
   - A generator script builds `install-assets/legacy/` from the five tags; commit its output.
   - Add the AGENTS.md split and the Justfile recipe split.
   - Tests use real v0.2.0 content with synthetic edits shaped like tripmates', plus one unresolvable case per shared file (a changed unslop rule, an unparseable Justfile) that must produce a conflict.
5. **Tripmates, on a clone only.**
   - `git clone ~/Projects/tripmates .tmp/tripmates-update`. The real repo is never touched.
   - Run the new binary's `unslop update --dry-run` and capture the output.
   - Run `unslop update`, then `git diff --stat` and `git diff`.
   - Run `just setup && just check` in the clone (uses the network for pnpm; this is manual verification, not a Go test).
   - Run `unslop update` again and check that everything is `same`.
   - On a second clone, edit a line of unslop's text in AGENTS.md and check that update reports the conflict, writes nothing else and exits 1; then that `--force` replaces it.
   - The report includes all of that output.
   - Test: every update action (`add`, `same`, `replace`, `keep`, `remove`, `merge`, `migrate`, `conflict`) is checked by at least one test; a full test run fails otherwise.
6. **One engine for init and update.**
   - Merge init and update into the single plan-then-apply engine described in "How init and update share code".
   - Under `--no-speckit`, init leaves the `pipx:specify-cli` line out of `mise.toml` (see "What init writes from now on").
   - The template's `.claude/settings.json` denies `git add`.

## Decisions

Decided by the owner on 2026-12-19.

1. **Seeded files are replaced while untouched**, rather than "never touched". This is the only way an untouched `check.yml` gets the secret-file check.
2. **CI is seeded, not owned.**
3. **Conflicts are all-or-nothing**, rather than updating everything except the conflicting files.
4. **Update requires a clean tree for the paths it writes**, with no override flag.
5. **Init on an installed repo stops and points to `unslop update`**, rather than today's `.unslop-new` behavior.
6. **State stays in `.unslop.json` at the root** (no rename), with managed non-Claude files in `.unslop/`.
7. **Overriding a recipe replaces it whole**, with a warning when unslop's version of an overridden recipe changes. `recipes.just` also exposes each recipe's body under a private name (`_unslop-check-fast`), so an override can depend on unslop's version and add its own steps. See "Adding steps to unslop's recipe" under Justfile.
8. **The legacy table is frozen** at v0.1.0 to v0.3.0 and never maintained again.
9. **Changing stack or lite during update is out of scope.** Update keeps what `.unslop.json` records. (Not answered separately; stays as proposed.)
10. **Brief correction:** the brief was wrong; tripmates' `mise.toml` is unedited.

Decided by the owner on 2026-12-20, after phase 4.

11. **The Spec Kit constitution path stays as built.** Update installs unslop's constitution over Spec Kit's blank `[PROJECT_NAME]` template.
12. **A legacy repo's settings and mise base is the release `.unslop.json` records**, falling back to the closest legacy version when that release has no such file.
13. **Merging init and update into one engine is phase 6**, together with the `specify-cli` line under `--no-speckit` and denying `git add` in the template settings.
