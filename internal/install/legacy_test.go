package install

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/echjosc/unslop"
)

const tanstack = "tanstack-start-cloudflare"

// installLegacy recreates what a legacy release installed, from the real
// files in the legacy table, in a new git repo with the .unslop.json that
// release wrote, and commits it.
func installLegacy(t *testing.T, release, stack string) string {
	t.Helper()
	table, err := loadLegacy(unslop.Legacy())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	for _, row := range table.rows {
		if row.release != release || row.stack != legacyStack(stack) {
			continue
		}
		data, err := fs.ReadFile(unslop.Legacy(), "files/"+row.blob)
		if err != nil {
			t.Fatal(err)
		}
		switch row.path {
		case "mise.toml":
			data, _ = pinUnslop(data, release)
		case constitutionPath:
			data = []byte(strings.ReplaceAll(string(data), "TODO(RATIFICATION_DATE)", "2026-01-15"))
		}
		if err := writeFile(filepath.Join(dir, filepath.FromSlash(row.path)), data, fileMode(row.path)); err != nil {
			t.Fatal(err)
		}
	}
	manifest := fmt.Sprintf(`{"version": %q, "speckit": true, "lite": false, "stack": %q}`, release, stack)
	if strings.HasPrefix(release, "v0.1.") {
		manifest = fmt.Sprintf(`{"version": %q, "speckit": true}`, release) // before stacks and lite
	}
	writeRepoFile(t, dir, ManifestFile, manifest+"\n")
	commitAll(t, dir)
	return dir
}

func legacyUpdateOpts(dir string) (UpdateOptions, *strings.Builder) {
	opts, _ := updateOpts(dir, unslop.Template())
	var out strings.Builder
	opts.Out, opts.Version = &out, "v0.4.0"
	return opts, &out
}

// editRepoFile replaces old with new in a file, and fails if old isn't there.
func editRepoFile(t *testing.T, dir, rel, old, new string) {
	t.Helper()
	content := read(t, filepath.Join(dir, rel))
	if !strings.Contains(content, old) {
		t.Fatalf("%s doesn't contain %q", rel, old)
	}
	writeRepoFile(t, dir, rel, strings.Replace(content, old, new, 1))
}

// newAgentsBlock returns the template AGENTS.md from its start marker on.
func newAgentsBlock(t *testing.T) string {
	t.Helper()
	agents := templateFile(t, "AGENTS.md")
	return agents[strings.Index(agents, agentsBlockStart):]
}

// Every legacy release, unedited, updates with no conflicts to exactly what
// a fresh install of this release would have, and a second run is all same.
func TestLegacyUneditedInstallsUpdateCleanly(t *testing.T) {
	for _, c := range []struct{ release, stack string }{
		{"v0.1.0", ""}, {"v0.1.1", ""}, {"v0.1.2", ""}, {"v0.2.0", ""}, {"v0.3.0", ""},
		{"v0.2.0", tanstack}, {"v0.3.0", tanstack},
	} {
		t.Run(c.release+"-"+legacyStack(c.stack), func(t *testing.T) {
			dir := installLegacy(t, c.release, c.stack)
			opts, out := legacyUpdateOpts(dir)
			res := mustUpdate(t, opts)
			if res.Conflicts != 0 || res.Migrated != 2 {
				t.Errorf("result = %+v, want 2 migrations and no conflicts\n%s", res, out)
			}
			if got := read(t, filepath.Join(dir, "Justfile")); got != templateFile(t, "Justfile") {
				t.Errorf("Justfile should be the importing one with no overrides:\n%s", got)
			}
			if got := read(t, filepath.Join(dir, "AGENTS.md")); got != templateFile(t, "AGENTS.md") {
				t.Errorf("unedited AGENTS.md should become the template's:\n%s", got)
			}
			recipes := templateFile(t, recipesPath)
			if c.stack != "" {
				recipes = stackFile(t, recipesPath)
			}
			if got := read(t, filepath.Join(dir, recipesPath)); got != recipes {
				t.Error(".unslop/recipes.just should be added")
			}
			for _, rel := range []string{hookPath, "ROADMAP.md", ".github/workflows/check.yml"} {
				if read(t, filepath.Join(dir, rel)) != templateFile(t, rel) {
					t.Errorf("unedited %s should be replaced with the new release's", rel)
				}
			}
			if m := readManifest(t, dir); m.Files[hookPath] == "" || m.Files[agentsBlockKey] == "" || m.Version != "v0.4.0" {
				t.Errorf("manifest should now record hashes: %+v", m)
			}

			commitAll(t, dir)
			opts, out = legacyUpdateOpts(dir)
			res = mustUpdate(t, opts)
			if res.Changed+res.Merged+res.Migrated+res.Kept+res.Conflicts != 0 {
				t.Errorf("second run = %+v, want everything same\n%s", res, out)
			}
		})
	}
}

// Shaped like the tripmates repo (installed with v0.2.0 and the stack): its
// AGENTS.md edits move outside the block, its Justfile edits went upstream so
// no overrides are kept, and the settings rules it added are now unslop's.
func TestLegacyTripmatesShapedRepoMigratesWithNoConflicts(t *testing.T) {
	dir := installLegacy(t, "v0.2.0", tanstack)
	agents := read(t, filepath.Join(dir, "AGENTS.md"))
	agents = strings.Replace(agents, "<!-- Replace with 2–3 sentences: what this project is, who uses it, and anything an agent must know before touching it. -->", "Tripmates plans group trips.", 1)
	agents = strings.Replace(agents, "- `ROADMAP.md` lists what's being worked on now, next and later.\n", "- `ROADMAP.md` lists what's being worked on now, next and later.\n- Use pnpm, never npm.\n", 1)
	agents = strings.Replace(agents, "## Commands\n", "## TanStack skills\n\n- Load the TanStack skills before routing work.\n\n## Commands\n", 1)
	writeRepoFile(t, dir, "AGENTS.md", strings.TrimSuffix(agents, "\n")) // the final newline was dropped too
	editRepoFile(t, dir, "Justfile", "    pnpm install\n", "    pnpm install\n    pnpm wrangler types\n")
	editRepoFile(t, dir, "Justfile", "wrangler.jsonc; then", "wrangler.jsonc && [ -d migrations ]; then")
	editRepoFile(t, dir, ".claude/settings.json", `"Read(./**/.env.*)"`, `"Read(./**/.env.*)",
      "Bash(just dev:*)",
      "Read(./**/.dev.vars)",
      "Read(./**/.dev.vars.*)"`)
	editRepoFile(t, dir, "ROADMAP.md", "## Now", "## Now\n\n- Trip invites")
	commitAll(t, dir)

	opts, out := legacyUpdateOpts(dir)
	opts.DryRun = true
	mustUpdate(t, opts)
	for _, want := range []string{"migrate  AGENTS.md", "migrate  Justfile", "AGENTS.md would become:", "Justfile would become:", "2 one-time migrations"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry run output is missing %q:\n%s", want, out)
		}
	}
	for _, rel := range []string{"AGENTS.md", "Justfile"} {
		if got := actionLine(out.String(), rel); got != "migrate" {
			t.Errorf("%s action = %q, want migrate", rel, got)
		}
	}

	opts, out = legacyUpdateOpts(dir)
	res := mustUpdate(t, opts)
	if res.Conflicts != 0 {
		t.Fatalf("want no conflicts:\n%s", out)
	}
	wantAgents := "# AGENTS.md\n\n## What this repo is\n\nTripmates plans group trips.\n\n" + newAgentsBlock(t) +
		"\n## How work flows in this repo\n\n- Use pnpm, never npm.\n\n## TanStack skills\n\n- Load the TanStack skills before routing work.\n"
	if got := read(t, filepath.Join(dir, "AGENTS.md")); got != wantAgents {
		t.Errorf("AGENTS.md:\n%s\nwant:\n%s", got, wantAgents)
	}
	if got := read(t, filepath.Join(dir, "Justfile")); got != templateFile(t, "Justfile") {
		t.Errorf("the converged recipes should be dropped, leaving the importing Justfile:\n%s", got)
	}
	settings := read(t, filepath.Join(dir, ".claude/settings.json"))
	if !strings.Contains(settings, "browser.sh") || !strings.Contains(out.String(), "3 of your entries are now unslop's") {
		t.Errorf("settings.json should gain browser.sh and adopt 3 entries:\n%s", out)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "mise.toml")), `"github:echjosc/unslop" = "0.4.0"`) {
		t.Error("mise.toml should gain the unslop pin")
	}
	if got := actionLine(out.String(), "ROADMAP.md"); got != "keep" {
		t.Errorf("ROADMAP.md action = %q, want keep", got)
	}
	if got := actionLine(out.String(), constitutionPath); got != "replace" {
		t.Errorf("the unedited constitution should be replace, got %q", got)
	}
	if got := read(t, filepath.Join(dir, constitutionPath)); withoutDateLine(got) != withoutDateLine(unslop.Constitution) {
		t.Errorf("the constitution should be the current one:\n%s", got)
	}
}

func TestLegacyAgentsConflictsWhenAnUnslopRuleChanged(t *testing.T) {
	dir := installLegacy(t, "v0.2.0", "")
	rule := "- **No new dependencies** unless the task allows them. Name any you add, and why, in your report."
	editRepoFile(t, dir, "AGENTS.md", rule, "- **New dependencies are fine.**")
	editRepoFile(t, dir, "AGENTS.md", "## Commands\n", "## Our notes\n\n- be kind\n\n## Commands\n")
	commitAll(t, dir)

	opts, out := legacyUpdateOpts(dir)
	if _, err := Update(opts); err == nil || actionLine(out.String(), "AGENTS.md") != "conflict" || !strings.Contains(out.String(), rule) {
		t.Fatalf("want an AGENTS.md conflict naming the changed rule, got %v:\n%s", err, out)
	}
	if status := git(t, dir, "status", "--porcelain"); status != "?? AGENTS.md.unslop-new\n" {
		t.Errorf("a conflict should write only AGENTS.md.unslop-new, got:\n%s", status)
	}
	proposed := read(t, filepath.Join(dir, "AGENTS.md.unslop-new"))
	if !strings.Contains(proposed, rule) || !strings.Contains(proposed, "## Our notes\n\n- be kind") {
		t.Errorf("the proposed file should restore unslop's rule and keep the project's section:\n%s", proposed)
	}

	if err := os.Remove(filepath.Join(dir, "AGENTS.md.unslop-new")); err != nil {
		t.Fatal(err)
	}
	opts, out = legacyUpdateOpts(dir)
	opts.Force = true
	mustUpdate(t, opts)
	if got := read(t, filepath.Join(dir, "AGENTS.md")); got != proposed {
		t.Errorf("--force should write the proposed file:\n%s", got)
	}
}

func TestLegacyJustfileConflictsWhenUnreadable(t *testing.T) {
	dir := installLegacy(t, "v0.3.0", "")
	editRepoFile(t, dir, "Justfile", "[private]\ndefault:", "mod tools\n\n[private]\ndefault:")
	commitAll(t, dir)

	for _, force := range []bool{false, true} {
		opts, out := legacyUpdateOpts(dir)
		opts.Force = force
		if _, err := Update(opts); err == nil || actionLine(out.String(), "Justfile") != "conflict" {
			t.Fatalf("force %v: an unreadable Justfile should conflict, got %v:\n%s", force, err, out)
		}
	}
	if got := read(t, filepath.Join(dir, "Justfile.unslop-new")); got != templateFile(t, "Justfile") {
		t.Errorf("Justfile.unslop-new should be the importing Justfile:\n%s", got)
	}

	// Rewritten by hand as the conflict says, the Justfile is the project's.
	writeRepoFile(t, dir, "Justfile", templateFile(t, "Justfile")+"\nmod tools\n")
	if err := os.Remove(filepath.Join(dir, "Justfile.unslop-new")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, dir)
	opts, out := legacyUpdateOpts(dir)
	mustUpdate(t, opts)
	if got := actionLine(out.String(), "Justfile"); got != "keep" {
		t.Errorf("a hand-migrated Justfile should be kept, got %q:\n%s", got, out)
	}
}

func TestLegacyJustfileKeepsTheProjectsRecipes(t *testing.T) {
	dir := installLegacy(t, "v0.1.2", "")
	editRepoFile(t, dir, "Justfile", "check-fast:\n    @just _todo check-fast\n", "check-fast:\n    go vet ./...\n")
	editRepoFile(t, dir, "Justfile", "# Everything CI runs", "# Deploy to staging\ndeploy:\n    ./deploy.sh\n\n# Everything CI runs")
	commitAll(t, dir)

	opts, out := legacyUpdateOpts(dir)
	res := mustUpdate(t, opts)
	if res.Conflicts != 0 {
		t.Fatalf("want no conflicts:\n%s", out)
	}
	want := templateFile(t, "Justfile") +
		"\n# Fast checks on what changed (lint, typecheck, unit tests). Should take seconds.\ncheck-fast:\n    go vet ./...\n" +
		"\n# Deploy to staging\ndeploy:\n    ./deploy.sh\n"
	if got := read(t, filepath.Join(dir, "Justfile")); got != want {
		t.Errorf("Justfile:\n%s\nwant:\n%s", got, want)
	}
	for _, want := range []string{"keeps your recipe check-fast, which replaces unslop's", "keeps your recipe deploy\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
}

func TestLegacyEditedOwnedFileConflicts(t *testing.T) {
	dir := installLegacy(t, "v0.2.0", "")
	editRepoFile(t, dir, hookPath, "#!/usr/bin/env bash\n", "#!/usr/bin/env bash\necho mine\n")
	commitAll(t, dir)
	opts, out := legacyUpdateOpts(dir)
	if _, err := Update(opts); err == nil || actionLine(out.String(), hookPath) != "conflict" {
		t.Errorf("an edited legacy hook should conflict, got %v:\n%s", err, out)
	}
	if status := git(t, dir, "status", "--porcelain"); status != "?? "+hookPath+".unslop-new\n" {
		t.Errorf("a conflict should change nothing else, got:\n%s", status)
	}
}

// A project that overrides a recipe whose unslop version changed is told,
// unless its override depends on unslop's version and so keeps getting it.
func TestUpdateWarnsAboutOverriddenRecipesThatChanged(t *testing.T) {
	old := copyFS(t, unslop.Template())
	recipes := templateFile(t, recipesPath)
	for _, name := range []string{"check-fast", "setup"} {
		recipes = strings.Replace(recipes, "    @just _todo "+name+"\n", "    echo old "+name+"\n    @just _todo "+name+"\n", 1)
	}
	old[recipesPath] = &fstest.MapFile{Data: []byte(recipes)}
	dir := installOld(t, old, nil)
	writeRepoFile(t, dir, "Justfile", templateFile(t, "Justfile")+"\ncheck-fast:\n    go vet ./...\n\nsetup: _unslop-setup\n    go mod download\n")
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	if !strings.Contains(out.String(), "warning: your check-fast replaces unslop's, which changed in this release") {
		t.Errorf("want a warning about check-fast:\n%s", out)
	}
	if strings.Contains(out.String(), "your setup replaces") {
		t.Errorf("setup depends on _unslop-setup, so it shouldn't be named:\n%s", out)
	}
}

// Init can't be rerun once installed, so a repo whose Spec Kit setup was
// skipped gets the constitution from update after running Spec Kit itself.
func TestUpdateInstallsConstitutionOverSpecKitsBlankOne(t *testing.T) {
	dir := installOld(t, unslop.Template(), func(opts *Options) { opts.SpecKit = true }) // Spec Kit isn't installed
	writeRepoFile(t, dir, constitutionPath, "# [PROJECT_NAME] Constitution\n")
	commitAll(t, dir)
	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	if got := read(t, filepath.Join(dir, constitutionPath)); !strings.Contains(got, "follows the unslop method") || !strings.Contains(got, "2026-12-20") {
		t.Errorf("want the unslop constitution dated today:\n%s\n%s", got, out)
	}
}

func TestParseJustfileRejectsWhatItCannotRead(t *testing.T) {
	for _, content := range []string{
		"mod tools\n",
		"x := if a == \"b\" {\n  \"c\"\n} else { \"d\" }\n",
		"x := `echo \\\n  hi`\n",
		"  indented:\n",
		"[private]\n\nhelper:\n    true\n",
	} {
		if _, err := parseJustfile([]byte(content)); err == nil {
			t.Errorf("parseJustfile(%q) should fail", content)
		}
	}
}
