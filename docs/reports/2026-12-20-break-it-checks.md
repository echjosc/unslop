# Break-it checks fail on the named test

## Task

ROADMAP.md Now: a break-it check must keep the code compiling and name the unit test expected to fail; plans and quickstarts write break-it steps that way (hit in tripmates 001, 003 and 004; in 004, two of four break-its failed `tsc` or Biome before the test ran).

## Changed

- Template rules
  - `template/AGENTS.md`: new hard rule in the unslop block, "A break-it check fails on its test": write the break so it still compiles; it counts only if `just check-fast` fails on the named test, not on formatting, lint or type checking.
  - `template/.claude/skills/unslop-verify/SKILL.md`: new step 5, run break-it checks so the test is what fails (still compiles, `just check-fast` fails on the named test, record it, edit back), and break by changing a value or condition rather than deleting code, since deletions leave unused variables or imports. Old steps 5–6 are now 6–7.
- Plan and quickstart guidance
  - `install-assets/constitution.md`: Principle I gains one sentence: a break-it check in a plan or quickstart names the unit test expected to fail and is written so it still compiles. The constitution is the only template text Spec Kit plans (and so quickstarts) against. Version bumped to 1.1.0; Last Amended is the `TODO(RATIFICATION_DATE)` placeholder the installer fills in, so there is no date to edit.
- Tests
  - `internal/install/legacy_test.go`: `TestLegacyTripmatesShapedRepoMigratesWithNoConflicts` expected the unedited v0.2.0 constitution to be `same`, which held only while the constitution text never changed. It now expects `replace` and checks the current constitution landed.
  - `internal/install/update_test.go`: new `TestUpdateConstitutionAlreadyCurrentIsSame`. The legacy test was the only coverage of update's "constitution already current → same" path (`planConstitution`); the new test installs the current embedded constitution and expects `same` with the file untouched, so future constitution edits don't break it. (Init's equivalent is already covered by `TestSpecKitRerunKeepsConstitution`.)

## Verified by

- `just check`: exit 0 (gofmt, vet, `go test ./...` all `ok`, shellcheck, check-no-silencing, dev-links, goreleaser check, build). The first run failed on the legacy test above (`the unedited constitution should be same, got "replace"`), which is the correct new behavior.
- Re-checked in a second session: `just check` exit 0 again; fresh `unslop init` into `scratch.sh new bk` shows the same three lines below; no other template file guides plans or quickstarts (only `install-assets/constitution.md`, which Spec Kit plans against).
- New test break-it: changed `updateSame` to `updateReplace` in `planConstitution` (still compiles); `go test -run TestUpdateConstitutionAlreadyCurrentIsSame` failed with `update_test.go:470: constitution action = "replace", want same`; edited back (no diff on `update.go`).
- Fresh install: `git init .tmp/bk && .tmp/unslop init .tmp/bk`, then grep:
  ```
  .tmp/bk/AGENTS.md:48:- **A break-it check fails on its test.** When you break code on purpose to prove a test catches it, write the break so it still compiles. It counts only if `just check-fast` fails on the named test, not on formatting, lint or type checking.
  .tmp/bk/.specify/memory/constitution.md:9:... "Tests pass" alone is not done. A break-it check in a plan or quickstart names the unit test expected to fail and is written so it still compiles.
  .tmp/bk/.claude/skills/unslop-verify/SKILL.md:17:5. **Run break-it checks so the test is what fails.** Write each break so it still compiles, run `just check-fast`, and confirm it fails on the test named for that break, not on formatting, lint or type checking. Record the failing test, then edit the code back.
  ```
- Update of a clone of tripmates (0.5.0): `.tmp/unslop update .tmp/tm`
  ```
  replace  .claude/skills/unslop-verify/SKILL.md
  replace  AGENTS.md                              (the unslop block; your text around it is kept)
  replace  .specify/memory/constitution.md
  unslop: 3 replaced, added or removed, 0 merged, 2 yours
  ```
  No conflicts; the constitution keeps `Ratified: 2026-12-19` and gets `Last Amended: 2026-12-20`. Scratch folders `.tmp/bk` and `.tmp/tm` deleted afterwards.

## Not done / deferred

- No mechanical check that a break-it failed in the test step: the rule relies on the agent reading `check-fast` output.

## Ladder suggestions

- A `just test`-only run per break-it would make "the test is what fails" direct, but it skips the compile step that check-fast catches; check-fast plus naming the test is the simpler rule for now. If agents still record format/type failures as passes, a small script that runs a break and greps the output for the named test would climb a rung.
- Tests that assert a template or install asset is unchanged since a legacy release break on any edit to that file; assert the decision (no conflict, current content) instead of the exact action where possible.

## Decisions for you

- None.

