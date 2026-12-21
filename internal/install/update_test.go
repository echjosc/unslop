package install

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/echjosc/unslop"
)

// --- helpers -----------------------------------------------------------------

// copyFS copies a template into a MapFS, so a test can build an "old" or
// "new" release from the real one.
func copyFS(t *testing.T, fsys fs.FS) fstest.MapFS {
	t.Helper()
	copied := fstest.MapFS{}
	err := fs.WalkDir(fsys, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, rel)
		copied[rel] = &fstest.MapFile{Data: data}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return copied
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't installed")
	}
	args = append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "test")
}

// installOld installs the old template as unslop v0.1.0 into a new git repo
// and commits it.
func installOld(t *testing.T, old fs.FS, configure func(*Options)) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	opts, _ := testOpts(t, dir)
	opts.Template = old
	opts.Version = "v0.1.0"
	if configure != nil {
		configure(&opts)
	}
	mustRun(t, opts)
	commitAll(t, dir)
	return dir
}

func updateOpts(dir string, template fs.FS) (UpdateOptions, *bytes.Buffer) {
	var out bytes.Buffer
	return UpdateOptions{
		Target:       dir,
		Version:      "v0.2.0",
		Template:     template,
		Stack:        unslop.Stack,
		Constitution: unslop.Constitution,
		Legacy:       unslop.Legacy(),
		Out:          &out,
		Now:          func() time.Time { return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) },
	}, &out
}

func mustUpdate(t *testing.T, opts UpdateOptions) UpdateResult {
	t.Helper()
	res, err := Update(opts)
	if err != nil {
		t.Fatalf("Update: %v\n%s", err, opts.Out)
	}
	return res
}

// actionLine finds the output line for rel and returns its action label.
// It records the label, so TestMain can check that every action is tested.
func actionLine(out, rel string) string {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == rel {
			testedUpdateActions.Store(updateAction(fields[0]), true)
			return fields[0]
		}
	}
	return ""
}

var testedUpdateActions sync.Map

// untestedUpdateActions lists the update actions no test read back with
// actionLine. Only meaningful after the whole package ran.
func untestedUpdateActions() []updateAction {
	var untested []updateAction
	for _, action := range []updateAction{updateAdd, updateSame, updateReplace, updateKeep, updateRemove, updateMerge, updateMigrate, updateConflict} {
		if _, ok := testedUpdateActions.Load(action); !ok {
			untested = append(untested, action)
		}
	}
	return untested
}

const hookPath = ".claude/hooks/check-on-stop.sh"

// --- update ------------------------------------------------------------------

func TestUpdateReplacesUneditedOwnedFiles(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("#!/usr/bin/env bash\necho old hook\n")}
	dir := installOld(t, old, nil)

	opts, out := updateOpts(dir, unslop.Template())
	res := mustUpdate(t, opts)

	if got := actionLine(out.String(), hookPath); got != "replace" {
		t.Errorf("hook action = %q, want replace\n%s", got, out)
	}
	if read(t, filepath.Join(dir, hookPath)) != templateFile(t, hookPath) {
		t.Error("the hook should now be the new release's")
	}
	if info, err := os.Stat(filepath.Join(dir, hookPath)); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("the replaced hook must stay executable: %v", err)
	}
	if res.Conflicts != 0 || res.Changed == 0 {
		t.Errorf("result = %+v", res)
	}
	m := readManifest(t, dir)
	if m.Version != "v0.2.0" || m.Files[hookPath] != normalizedHash([]byte(templateFile(t, hookPath))) {
		t.Errorf("manifest version %s, hook hash %s: want the new release recorded", m.Version, m.Files[hookPath])
	}
}

// Most local edits in real installs were fixes that later went upstream
// (docs/update.md, "Edits converge"). Those must not be conflicts.
func TestUpdateConvergedEditIsSame(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("#!/usr/bin/env bash\necho old hook\n")}
	dir := installOld(t, old, nil)
	writeRepoFile(t, dir, hookPath, strings.TrimRight(templateFile(t, hookPath), "\n")) // and the final newline dropped
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	if got := actionLine(out.String(), hookPath); got != "same" {
		t.Errorf("hook action = %q, want same\n%s", got, out)
	}
}

func TestUpdateDriftIsAConflictThatChangesNothing(t *testing.T) {
	const reviewer = ".claude/agents/unslop-reviewer.md"
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("#!/usr/bin/env bash\necho old hook\n")}
	old[reviewer] = &fstest.MapFile{Data: []byte("old reviewer\n")}
	dir := installOld(t, old, nil)
	writeRepoFile(t, dir, hookPath, "#!/usr/bin/env bash\necho my hook\n")
	commitAll(t, dir)
	manifestBefore := read(t, filepath.Join(dir, ManifestFile))

	opts, out := updateOpts(dir, unslop.Template())
	res, err := Update(opts)
	if err == nil || !strings.Contains(err.Error(), "1 conflict") {
		t.Fatalf("want a conflict error, got %v\n%s", err, out)
	}
	if res.Conflicts != 1 || actionLine(out.String(), hookPath) != "conflict" {
		t.Errorf("result %+v; want the hook reported as a conflict\n%s", res, out)
	}
	if read(t, filepath.Join(dir, hookPath)) != "#!/usr/bin/env bash\necho my hook\n" {
		t.Error("the edited hook must be left alone")
	}
	if read(t, filepath.Join(dir, hookPath+".unslop-new")) != templateFile(t, hookPath) {
		t.Error("the new hook should be written to .unslop-new")
	}
	if read(t, filepath.Join(dir, reviewer)) != "old reviewer\n" {
		t.Error("a conflict must stop every other file from changing too")
	}
	if read(t, filepath.Join(dir, ManifestFile)) != manifestBefore {
		t.Error("a conflict must leave .unslop.json alone")
	}
	if !strings.Contains(out.String(), "commit your edits, then run unslop update --force") {
		t.Errorf("the conflict message should say --force needs the edits committed\n%s", out)
	}

	if err := os.Remove(filepath.Join(dir, hookPath+".unslop-new")); err != nil {
		t.Fatal(err)
	}
	opts.Force = true
	mustUpdate(t, opts)
	if read(t, filepath.Join(dir, hookPath)) != templateFile(t, hookPath) || read(t, filepath.Join(dir, reviewer)) != templateFile(t, reviewer) {
		t.Error("--force should replace the edited hook and update the rest")
	}
}

func TestUpdateSeededFiles(t *testing.T) {
	const ci = ".github/workflows/check.yml"
	old := copyFS(t, unslop.Template())
	old["ROADMAP.md"] = &fstest.MapFile{Data: []byte("# old roadmap\n")}
	old[ci] = &fstest.MapFile{Data: []byte("name: old\n")}
	dir := installOld(t, old, nil)
	writeRepoFile(t, dir, "ROADMAP.md", "# our roadmap\n")
	writeRepoFile(t, dir, "contracts/README.md", "# our contracts\n")
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)

	if got := actionLine(out.String(), "ROADMAP.md"); got != "keep" || !strings.Contains(out.String(), "unslop's version changed") {
		t.Errorf("edited ROADMAP.md: action %q, want keep with a note\n%s", got, out)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.Contains(line, "contracts/README.md") && !strings.HasSuffix(line, "(yours)") {
			t.Errorf("an edited seeded file whose upstream didn't change should say only (yours): %q", line)
		}
	}
	if read(t, filepath.Join(dir, "ROADMAP.md")) != "# our roadmap\n" {
		t.Error("an edited seeded file must be left alone")
	}
	if got := actionLine(out.String(), ci); got != "replace" || read(t, filepath.Join(dir, ci)) != templateFile(t, ci) {
		t.Errorf("unedited CI: action %q, want replace with the new workflow", got)
	}
	if m := readManifest(t, dir); m.Files["ROADMAP.md"] != normalizedHash([]byte("# old roadmap\n")) {
		t.Error("a kept seeded file keeps the hash of what unslop wrote")
	}
}

func TestUpdateRemovesFilesUnslopDropped(t *testing.T) {
	const garden = ".claude/skills/unslop-garden/SKILL.md"
	const ladder = ".claude/skills/unslop-ladder/SKILL.md"
	newRelease := copyFS(t, unslop.Template())
	delete(newRelease, garden)
	delete(newRelease, ladder)
	delete(newRelease, "docs/FEATURE-MAP.md")
	dir := installOld(t, unslop.Template(), nil)
	writeRepoFile(t, dir, ladder, "my ladder\n")
	commitAll(t, dir)

	opts, out := updateOpts(dir, newRelease)
	if _, err := Update(opts); err == nil || actionLine(out.String(), ladder) != "conflict" {
		t.Fatalf("an edited owned file unslop dropped should conflict: err %v\n%s", err, out)
	}

	opts, out = updateOpts(dir, newRelease)
	opts.Force = true
	mustUpdate(t, opts)
	if got := actionLine(out.String(), garden); got != "remove" {
		t.Errorf("unedited %s action = %q, want remove\n%s", garden, got, out)
	}
	for _, rel := range []string{garden, ladder} {
		if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Errorf("%s should be removed: %v\n%s", rel, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "docs/FEATURE-MAP.md")); err != nil {
		t.Errorf("a seeded file unslop dropped is the project's and stays: %v", err)
	}
	m := readManifest(t, dir)
	for _, rel := range []string{garden, ladder, "docs/FEATURE-MAP.md"} {
		if _, ok := m.Files[rel]; ok {
			t.Errorf("%s should be dropped from the record", rel)
		}
	}
}

func TestUpdateMergesSettingsEntries(t *testing.T) {
	const browserRule = "Bash(.claude/skills/unslop-verify/bin/browser.sh:*)"
	old := copyFS(t, unslop.Template())
	settings := templateFile(t, ".claude/settings.json")
	settings = strings.Replace(settings, "      \""+browserRule+"\",\n", "", 1)
	settings = strings.Replace(settings, "      \"Read(./**/.dev.vars)\",\n", "      \"Bash(old:*)\",\n", 1)
	old[".claude/settings.json"] = &fstest.MapFile{Data: []byte(settings)}
	dir := installOld(t, old, nil)

	local := strings.Replace(settings, "{\n  \"permissions\"", "{\n  \"model\": \"x\",\n  \"permissions\"", 1)
	local = strings.Replace(local, "\"Bash(just:*)\",", "\"Bash(just:*)\",\n      \"Bash(make && echo <ok>:*)\",", 1)
	local = strings.Replace(local, "\"Bash(old:*)\",", "\"Bash(old:*)\",\n      \"Read(./**/.dev.vars)\",", 1)
	writeRepoFile(t, dir, ".claude/settings.json", local)
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)

	got := read(t, filepath.Join(dir, ".claude/settings.json"))
	entries, err := settingsEntries([]byte(got))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(entries["permissions.allow"], browserRule) {
		t.Errorf("the new allow rule should be added:\n%s", got)
	}
	if slices.Contains(entries["permissions.deny"], "Bash(old:*)") {
		t.Errorf("the deny rule unslop dropped should be removed:\n%s", got)
	}
	if !strings.Contains(got, `"Bash(make && echo <ok>:*)"`) || !strings.HasPrefix(got, "{\n  \"model\": \"x\",\n  \"permissions\"") {
		t.Errorf("the project's entries and key order must stay, unescaped:\n%s", got)
	}
	if !strings.Contains(out.String(), "1 of your entries are now unslop's") || actionLine(out.String(), ".claude/settings.json") != "merge" {
		t.Errorf("want a merge that adopts the project's .dev.vars rule:\n%s", out)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Errorf("merged settings.json isn't valid JSON: %v", err)
	}
	m := readManifest(t, dir)
	if !slices.Contains(m.Settings["permissions.deny"], "Read(./**/.dev.vars)") || slices.Contains(m.Settings["permissions.deny"], "Bash(old:*)") {
		t.Errorf("recorded settings = %v, want unslop's new entries", m.Settings)
	}
}

func TestMergeSettingsStopHooks(t *testing.T) {
	newContent := []byte(templateFile(t, ".claude/settings.json"))
	local := []byte(`{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "old-hook.sh"}, {"type": "command", "command": "mine.sh"}]}, {"hooks": [{"type": "command", "command": "gone.sh"}]}]}}`)
	base := map[string][]string{"hooks.Stop": {"old-hook.sh", "gone.sh"}}

	merged, _, err := mergeSettings(local, newContent, base)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := settingsEntries(merged)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mine.sh", `"$CLAUDE_PROJECT_DIR"/.claude/hooks/check-on-stop.sh`}
	if !slices.Equal(entries["hooks.Stop"], want) {
		t.Errorf("Stop hooks = %v, want %v\n%s", entries["hooks.Stop"], want, merged)
	}
	if strings.Count(string(merged), `"hooks": [`) != 2 {
		t.Errorf("the emptied matcher should be removed and the new hook get its own:\n%s", merged)
	}
}

func TestUpdateMergesMiseTools(t *testing.T) {
	old := copyFS(t, unslop.Template())
	mise := templateFile(t, "mise.toml")
	mise = strings.Replace(mise, "uv = \"latest\"   # installs Python-based tools like Spec Kit\n", "", 1)
	mise += "go = \"1.0\"\nruby = \"3\"\n"
	old["mise.toml"] = &fstest.MapFile{Data: []byte(mise)}
	dir := installOld(t, old, nil)

	local := read(t, filepath.Join(dir, "mise.toml"))
	local = strings.Replace(local, `just = "latest"`, `just = "1.59.0"`, 1)
	local = strings.Replace(local, `ruby = "3"`, `ruby = "3.4"`, 1)
	local += "\n[env]\nFOO = \"1\"\n"
	writeRepoFile(t, dir, "mise.toml", local)
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)

	got := read(t, filepath.Join(dir, "mise.toml"))
	tools, err := miseTools([]byte(got))
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	want := map[string]string{
		"just": "1.59.0", "jq": "latest", "uv": "latest", "pipx:specify-cli": "latest",
		unslopPinKey: "0.2.0", "ruby": "3.4",
	}
	if len(tools) != len(want) {
		t.Errorf("tools = %v, want %v\n%s", tools, want, got)
	}
	for key, value := range want {
		if tools[key] != value {
			t.Errorf("%s = %q, want %q\n%s", key, tools[key], value, got)
		}
	}
	if !strings.Contains(got, "# drives the browser for browser.sh") || !strings.HasSuffix(got, "[env]\nFOO = \"1\"\n") {
		t.Errorf("comments and other tables must stay:\n%s", got)
	}
	if strings.Index(got, "uv = ") > strings.Index(got, "[env]") {
		t.Errorf("a new tool belongs in [tools]:\n%s", got)
	}
	if !strings.Contains(out.String(), `- "go" = "1.0"`) {
		t.Errorf("want the removal listed:\n%s", out)
	}
}

func TestMergeMiseRejectsWhatItCannotRead(t *testing.T) {
	newContent := []byte("[tools]\njust = \"latest\"\n")
	for _, local := range []string{"", "[env]\nA = \"1\"\n", "[tools]\nnode = { version = \"22\" }\n"} {
		if _, _, err := mergeMise([]byte(local), newContent, nil); err == nil {
			t.Errorf("mergeMise(%q) should fail", local)
		}
	}
}

func TestUpdateAgentsBlockKeepsTheProjectsText(t *testing.T) {
	old := copyFS(t, unslop.Template())
	agents := templateFile(t, "AGENTS.md")
	agents = strings.Replace(agents, agentsBlockEnd, "- an old rule\n"+agentsBlockEnd, 1)
	old["AGENTS.md"] = &fstest.MapFile{Data: []byte(agents)}
	dir := installOld(t, old, nil)
	local := strings.Replace(agents, "## What this repo is\n", "## What this repo is\n\nOur shop.\n", 1) + "\n## Our rules\n\n- be kind\n"
	writeRepoFile(t, dir, "AGENTS.md", local)
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	got := read(t, filepath.Join(dir, "AGENTS.md"))
	if strings.Contains(got, "an old rule") || !strings.Contains(got, "Our shop.") || !strings.Contains(got, "## Our rules\n\n- be kind\n") {
		t.Errorf("want the new block with the project's text around it:\n%s", got)
	}
	newBlock, _ := agentsBlock([]byte(templateFile(t, "AGENTS.md")))
	if gotBlock, err := agentsBlock([]byte(got)); err != nil || string(gotBlock) != string(newBlock) {
		t.Errorf("block should be the new release's (err %v)", err)
	}

	writeRepoFile(t, dir, "AGENTS.md", strings.Replace(got, agentsBlockEnd, "- my rule\n"+agentsBlockEnd, 1))
	commitAll(t, dir)
	opts, out = updateOpts(dir, unslop.Template())
	if _, err := Update(opts); err == nil || actionLine(out.String(), "AGENTS.md") != "conflict" {
		t.Errorf("an edit inside the block should conflict: err %v\n%s", err, out)
	}
}

func TestUpdateConstitutionKeepsRatifiedDate(t *testing.T) {
	dir := installOld(t, unslop.Template(), func(opts *Options) {
		t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
		opts.SpecKit = true
		opts.Constitution = strings.Replace(unslop.Constitution, "## ", "## Old\n\n## ", 1)
	})

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	if got := actionLine(out.String(), constitutionPath); got != "replace" {
		t.Errorf("constitution action = %q, want replace\n%s", got, out)
	}
	got := read(t, filepath.Join(dir, constitutionPath))
	if !strings.Contains(got, "**Ratified**: 2026-12-18 | **Last Amended**: 2026-12-20") || strings.Contains(got, "## Old") {
		t.Errorf("want the new text, the original Ratified date and today's Last Amended:\n%s", got)
	}
}

// The fixture is the current embedded constitution, so editing it never breaks
// this test (the legacy test used a v0.2.0 copy and broke on the first edit).
func TestUpdateConstitutionAlreadyCurrentIsSame(t *testing.T) {
	dir := installOld(t, unslop.Template(), func(opts *Options) {
		t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
		opts.SpecKit = true
	})
	before := read(t, filepath.Join(dir, constitutionPath))

	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	if got := actionLine(out.String(), constitutionPath); got != "same" {
		t.Errorf("constitution action = %q, want same\n%s", got, out)
	}
	if got := read(t, filepath.Join(dir, constitutionPath)); got != before {
		t.Errorf("an up-to-date constitution must be left as is:\n%s", got)
	}
}

// Running update twice in a row must change nothing the second time.
func TestUpdateSecondRunIsAllSame(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("old\n")}
	old["mise.toml"] = &fstest.MapFile{Data: []byte(templateFile(t, "mise.toml") + "go = \"1.0\"\n")}
	dir := installOld(t, old, func(opts *Options) {
		stack, err := unslop.Stack("tanstack-start-cloudflare")
		if err != nil {
			t.Fatal(err)
		}
		opts.Stack, opts.StackName = stack, "tanstack-start-cloudflare"
	})
	opts, _ := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	res := mustUpdate(t, opts)
	if res.Changed != 0 || res.Merged != 0 || res.Conflicts != 0 || res.Kept != 0 {
		t.Errorf("second run = %+v, want everything same\n%s", res, out)
	}
	if status := git(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("second run changed files:\n%s", status)
	}
}

// Guards against the clean-tree gate counting .unslop.json when update
// wouldn't change it, which made a rerun after an uncommitted update refuse.
func TestUpdateSecondRunWithoutCommitIsANoOp(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("old\n")}
	dir := installOld(t, old, nil)
	opts, _ := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	diffAfterFirstRun := git(t, dir, "diff")

	opts, out := updateOpts(dir, unslop.Template())
	res := mustUpdate(t, opts)
	if res.Changed != 0 || res.Merged != 0 || !strings.Contains(out.String(), "Already up to date.") {
		t.Errorf("second run = %+v, want a no-op\n%s", res, out)
	}
	if git(t, dir, "diff") != diffAfterFirstRun {
		t.Error("the second run must not change anything")
	}
}

func TestUpdateForceRefusesUncommittedEdits(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("old\n")}
	dir := installOld(t, old, nil)
	writeRepoFile(t, dir, hookPath, "#!/usr/bin/env bash\necho my hook\n")

	opts, _ := updateOpts(dir, unslop.Template())
	opts.Force = true
	if _, err := Update(opts); err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if read(t, filepath.Join(dir, hookPath)) != "#!/usr/bin/env bash\necho my hook\n" {
		t.Error("--force must not replace uncommitted edits")
	}
}

func TestUpdateDryRunWithNothingToChangeIsUpToDate(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("old\n")}
	dir := installOld(t, old, nil)
	opts, _ := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	commitAll(t, dir)

	opts, out := updateOpts(dir, unslop.Template())
	opts.DryRun = true
	mustUpdate(t, opts)
	if !strings.Contains(out.String(), "Already up to date.") || strings.Contains(out.String(), "Review the changes above") {
		t.Errorf("a dry run with nothing to change should say it's up to date\n%s", out)
	}
}

func TestUpdateDryRunWritesNothing(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("old\n")}
	dir := installOld(t, old, nil)
	opts, out := updateOpts(dir, unslop.Template())
	opts.DryRun = true
	res := mustUpdate(t, opts)
	if res.Changed == 0 || !strings.Contains(out.String(), "nothing will be written") {
		t.Errorf("dry run = %+v\n%s", res, out)
	}
	if status := git(t, dir, "status", "--porcelain"); status != "" {
		t.Errorf("dry run changed files:\n%s", status)
	}
}

func TestUpdateRefusesUncommittedChanges(t *testing.T) {
	old := copyFS(t, unslop.Template())
	old[hookPath] = &fstest.MapFile{Data: []byte("old\n")}
	dir := installOld(t, old, nil)
	writeRepoFile(t, dir, ManifestFile, read(t, filepath.Join(dir, ManifestFile))+"\n")

	opts, _ := updateOpts(dir, unslop.Template())
	if _, err := Update(opts); err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if read(t, filepath.Join(dir, hookPath)) != "old\n" {
		t.Error("a refused update must write nothing")
	}
}

func TestUpdateRefusesOutsideGit(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	uopts, _ := updateOpts(dir, unslop.Template())
	if _, err := Update(uopts); err == nil || !strings.Contains(err.Error(), "git repository") {
		t.Errorf("want a refusal outside git, got %v", err)
	}
}

func TestUpdateRefusesToDowngrade(t *testing.T) {
	dir := installOld(t, unslop.Template(), func(opts *Options) { opts.Version = "v0.3.0" })
	opts, _ := updateOpts(dir, unslop.Template())
	if _, err := Update(opts); err == nil || !strings.Contains(err.Error(), "newer than this unslop") {
		t.Errorf("want a downgrade refusal, got %v", err)
	}
}

func TestUpdateRefusesMissingInstalls(t *testing.T) {
	dir := t.TempDir()
	opts, _ := updateOpts(dir, unslop.Template())
	opts.DryRun = true
	if _, err := Update(opts); err == nil || !strings.Contains(err.Error(), "unslop init") {
		t.Errorf("no .unslop.json: want a pointer to init, got %v", err)
	}
}

func TestNewerRelease(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v0.3.0", "v0.2.0", true},
		{"0.10.0", "v0.9.9", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.2.0", "v1.0.0", false},
		{"dev", "v0.1.0", false},
		{"v9.9.9", "dev", false},
	} {
		if got := newerRelease(c.a, c.b); got != c.want {
			t.Errorf("newerRelease(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// A missing owned file is added back. planUpdate once kept the "file not
// found" error from reading it and failed the whole update instead.
func TestUpdateAddsAMissingOwnedFile(t *testing.T) {
	dir := installOld(t, unslop.Template(), nil)
	git(t, dir, "rm", "-q", hookPath)
	commitAll(t, dir)
	opts, out := updateOpts(dir, unslop.Template())
	mustUpdate(t, opts)
	if got := actionLine(out.String(), hookPath); got != "add" || read(t, filepath.Join(dir, hookPath)) != templateFile(t, hookPath) {
		t.Errorf("hook action = %q, want add\n%s", got, out)
	}
}
