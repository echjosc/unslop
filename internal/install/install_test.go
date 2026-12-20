package install

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/echjosc/unslop"
)

// --- helpers -----------------------------------------------------------------

// testOpts returns options with external tools disabled, so tests are
// hermetic unless they opt in.
func testOpts(t *testing.T, target string) (Options, *bytes.Buffer) {
	t.Helper()
	t.Setenv("UNSLOP_MISE", "")    // no mise unless a test provides a fake
	t.Setenv("UNSLOP_SPECIFY", "") // no Spec Kit unless a test provides a fake
	var out bytes.Buffer
	return Options{
		Target:       target,
		SpecKit:      false,
		Tools:        false,
		Version:      "v9.9.9-test",
		Template:     unslop.Template(),
		Constitution: unslop.Constitution,
		Out:          &out,
		Now:          func() time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) },
	}, &out
}

func mustRun(t *testing.T, opts Options) Result {
	t.Helper()
	res, err := Run(opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

func templateFileCount(t *testing.T) int {
	t.Helper()
	n := 0
	err := fs.WalkDir(unslop.Template(), ".", func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func countFiles(t *testing.T, dir string, match func(string) bool) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && match(p) {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// fakeScript writes an executable shell script and returns its path.
func fakeScript(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/usr/bin/env bash\nset -eu\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// fakeSpecify mimics `specify init`: it creates a blank constitution.
func fakeSpecify(t *testing.T) string {
	return fakeScript(t, "specify", `mkdir -p .specify/memory
printf '# [PROJECT_NAME] Constitution\n' > .specify/memory/constitution.md
`)
}

// fakeMise records each call in a log file and fails `which` so Spec Kit
// resolution doesn't go through it.
func fakeMise(t *testing.T) (path, log string) {
	log = filepath.Join(t.TempDir(), "mise.log")
	path = fakeScript(t, "mise", `echo "$*" >> "`+log+`"
[ "$1" = "which" ] && exit 1
exit 0
`)
	return path, log
}

// forgetInstall removes .unslop.json, so a second init sees a repo whose
// files already match instead of an installed one, which init refuses.
func forgetInstall(t *testing.T, dir string) {
	t.Helper()
	if err := os.Remove(filepath.Join(dir, ManifestFile)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// --- installer ---------------------------------------------------------------

func TestDryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	opts.DryRun = true
	opts.SpecKit = true
	opts.Tools = true
	res := mustRun(t, opts)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("dry run wrote %d entries", len(entries))
	}
	if res.Added != templateFileCount(t) {
		t.Errorf("dry run reported %d to add, want %d", res.Added, templateFileCount(t))
	}
}

func TestWriteAddsEveryTemplateFile(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)

	got := countFiles(t, dir, func(p string) bool { return filepath.Base(p) != ManifestFile })
	if want := templateFileCount(t); got != want {
		t.Errorf("installed %d files, want %d", got, want)
	}
	info, err := os.Stat(filepath.Join(dir, ".claude/hooks/check-on-stop.sh"))
	if err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("hook must be executable, got %v (err %v)", info.Mode(), err)
	}
	var v any
	if err := json.Unmarshal([]byte(read(t, filepath.Join(dir, ".claude/settings.json"))), &v); err != nil {
		t.Errorf("settings.json is not valid JSON: %v", err)
	}
}

func TestManifestRecordsVersion(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	var m manifest
	if err := json.Unmarshal([]byte(read(t, filepath.Join(dir, ManifestFile))), &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != "v9.9.9-test" {
		t.Errorf("manifest version = %q", m.Version)
	}
}

func TestInitStopsOnAnInstalledRepo(t *testing.T) {
	dir := t.TempDir()
	opts, out := testOpts(t, dir)
	mustRun(t, opts)
	hook := filepath.Join(dir, ".claude/hooks/check-on-stop.sh")
	if err := os.WriteFile(hook, []byte("edited\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []bool{true, false} {
		opts.DryRun = dryRun
		out.Reset()
		if _, err := Run(opts); err == nil || !strings.Contains(err.Error(), "run unslop update") {
			t.Errorf("dry run %v: want a pointer to unslop update, got %v", dryRun, err)
		}
		if out.Len() != 0 {
			t.Errorf("dry run %v: init should stop before printing anything, got:\n%s", dryRun, out)
		}
	}
	if n := countFiles(t, dir, func(p string) bool { return strings.HasSuffix(p, ".unslop-new") }); n != 0 {
		t.Errorf("init on an installed repo wrote %d .unslop-new files", n)
	}
}

func TestInitAdoptsIdenticalFiles(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	forgetInstall(t, dir)
	res := mustRun(t, opts)
	if res.Added != 0 || res.Merge != 0 || res.Same != templateFileCount(t) {
		t.Errorf("rerun = %+v, want everything same", res)
	}
	if n := countFiles(t, dir, func(p string) bool { return strings.HasSuffix(p, ".unslop-new") }); n != 0 {
		t.Errorf("rerun created %d .unslop-new files", n)
	}
}

func TestRerunRestoresHookExecutable(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	hook := filepath.Join(dir, ".claude/hooks/check-on-stop.sh")
	if err := os.Chmod(hook, 0o644); err != nil {
		t.Fatal(err)
	}
	forgetInstall(t, dir)
	mustRun(t, opts)
	if info, _ := os.Stat(hook); info.Mode()&0o111 == 0 {
		t.Error("rerun should make the hook executable again")
	}
}

func TestExistingFileIsNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("my own rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts, _ := testOpts(t, dir)
	res := mustRun(t, opts)
	if got := read(t, filepath.Join(dir, "AGENTS.md")); got != "my own rules\n" {
		t.Errorf("AGENTS.md was changed to %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md.unslop-new")); err != nil {
		t.Error("expected AGENTS.md.unslop-new")
	}
	if res.Merge != 1 {
		t.Errorf("merge count = %d, want 1", res.Merge)
	}
}

func TestMissingTargetIsAnError(t *testing.T) {
	opts, _ := testOpts(t, filepath.Join(t.TempDir(), "nope"))
	if _, err := Run(opts); err == nil {
		t.Error("expected an error for a missing target directory")
	}
}

// --- lite --------------------------------------------------------------------

func installedFiles(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Base(p) != ManifestFile {
			rel, _ := filepath.Rel(dir, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestLiteInstallsOnlyTheCore(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	opts.Lite = true
	mustRun(t, opts)

	got := strings.Join(installedFiles(t, dir), " ")
	want := ".claude/hooks/check-on-stop.sh .claude/settings.json .claude/skills/unslop-verify/bin/browser.sh .claude/skills/unslop-verify/bin/devserver.sh .claude/skills/unslop-verify/bin/scratch.sh .unslop/recipes.just AGENTS.md CLAUDE.md Justfile"
	if got != want {
		t.Errorf("lite installed:\n  %s\nwant:\n  %s", got, want)
	}
	var m manifest
	if err := json.Unmarshal([]byte(read(t, filepath.Join(dir, ManifestFile))), &m); err != nil {
		t.Fatal(err)
	}
	if !m.Lite || m.SpecKit {
		t.Errorf("manifest = %+v, want lite and no speckit", m)
	}
}

func TestLiteSkipsSpecKitAndTools(t *testing.T) {
	dir := t.TempDir()
	opts, out := testOpts(t, dir)
	t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
	mise, log := fakeMise(t)
	t.Setenv("UNSLOP_MISE", mise)
	opts.Lite = true
	opts.SpecKit = true
	opts.Tools = true
	mustRun(t, opts)
	if isDir(filepath.Join(dir, ".specify")) {
		t.Error("lite must not set up Spec Kit")
	}
	if _, err := os.Stat(log); err == nil {
		t.Errorf("lite installs no mise.toml, so mise must not run, calls: %q", read(t, log))
	}
	if strings.Contains(out.String(), "mise.toml") {
		t.Errorf("lite next steps must not mention mise.toml:\n%s", out)
	}
}

// settings.json must not point at anything a lite install leaves out.
func TestLiteSettingsReferenceOnlyInstalledFiles(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	opts.Lite = true
	mustRun(t, opts)

	settings := read(t, filepath.Join(dir, ".claude/settings.json"))
	for _, ref := range regexp.MustCompile(`\.claude/[A-Za-z0-9_./-]+`).FindAllString(settings, -1) {
		if _, err := os.Stat(filepath.Join(dir, ref)); err != nil {
			t.Errorf("settings.json references %s, which lite didn't install", ref)
		}
	}
}

// --- stacks ------------------------------------------------------------------

func stackOpts(t *testing.T, dir string) (Options, *bytes.Buffer) {
	t.Helper()
	opts, out := testOpts(t, dir)
	stack, err := unslop.Stack("tanstack-start-cloudflare")
	if err != nil {
		t.Fatal(err)
	}
	opts.Stack = stack
	opts.StackName = "tanstack-start-cloudflare"
	return opts, out
}

func stackRecipes(t *testing.T) string {
	t.Helper()
	return stackFile(t, ".unslop/recipes.just")
}

func templateFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := fs.ReadFile(unslop.Template(), rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func stackFile(t *testing.T, rel string) string {
	t.Helper()
	stack, err := unslop.Stack("tanstack-start-cloudflare")
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.ReadFile(stack, rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStackReplacesRecipes(t *testing.T) {
	dir := t.TempDir()
	opts, out := stackOpts(t, dir)
	res := mustRun(t, opts)

	recipes := read(t, filepath.Join(dir, ".unslop/recipes.just"))
	if recipes != stackRecipes(t) {
		t.Error(".unslop/recipes.just should be the stack's")
	}
	if strings.Contains(recipes, "_todo") {
		t.Error("a stack's recipes must not contain placeholders")
	}
	if read(t, filepath.Join(dir, "Justfile")) != templateFile(t, "Justfile") {
		t.Error("Justfile should be the template's, which imports the stack's recipes")
	}
	if want := templateFileCount(t) + 3; res.Added != want {
		t.Errorf("added %d files, want the full template plus vitest.config.ts, serverfn.sh and serverfn.mjs (%d)", res.Added, want)
	}
	if strings.Contains(out.String(), "Implement the five recipes") {
		t.Errorf("next steps should skip implementing recipes when a stack is used:\n%s", out)
	}
	firstRun := "Follow the first-run notes for tanstack-start-cloudflare: https://github.com/echjosc/unslop/blob/main/stacks/tanstack-start-cloudflare.md#first-run-on-a-fresh-scaffold"
	if !strings.Contains(out.String(), firstRun) {
		t.Errorf("next steps should link to the stack's first-run notes:\n%s", out)
	}
}

// Every file in a stack's folder must be installed, either replacing the
// template file at its path or added. An earlier version only took stack files
// that replaced a template file, so any other stack file was silently dropped.
func TestEveryStackFileIsInstalled(t *testing.T) {
	for _, name := range unslop.StackNames() {
		stack, err := unslop.Stack(name)
		if err != nil {
			t.Fatal(err)
		}
		opts, _ := testOpts(t, t.TempDir())
		opts.Stack = stack
		files, err := harnessFiles(opts)
		if err != nil {
			t.Fatal(err)
		}
		fromStack := map[string]bool{}
		for _, file := range files {
			if file.source == stack {
				fromStack[file.rel] = true
			}
		}
		err = fs.WalkDir(stack, ".", func(rel string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !fromStack[rel] {
				t.Errorf("stacks/%s/%s is not in the install set", name, rel)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestStackAddsFilesNotInTemplate(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	opts.Stack = fstest.MapFS{
		"Justfile":     {Data: []byte("stack justfile\n")},
		"biome.json":   {Data: []byte("{}\n")},
		"tools/run.sh": {Data: []byte("#!/usr/bin/env bash\n")},
	}
	res := mustRun(t, opts)
	if got := read(t, filepath.Join(dir, "Justfile")); got != "stack justfile\n" {
		t.Errorf("Justfile = %q, want the stack's", got)
	}
	if got := read(t, filepath.Join(dir, "biome.json")); got != "{}\n" {
		t.Errorf("biome.json = %q, want the stack's", got)
	}
	if info, err := os.Stat(filepath.Join(dir, "tools/run.sh")); err != nil || info.Mode()&0o111 == 0 {
		t.Errorf("an added stack script must be installed and executable (err %v)", err)
	}
	if want := templateFileCount(t) + 2; res.Added != want {
		t.Errorf("added %d files, want %d", res.Added, want)
	}
}

func TestManifestRecordsStack(t *testing.T) {
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	opts.StackName = "tanstack-start-cloudflare"
	mustRun(t, opts)
	var m manifest
	if err := json.Unmarshal([]byte(read(t, filepath.Join(dir, ManifestFile))), &m); err != nil {
		t.Fatal(err)
	}
	if m.Stack != "tanstack-start-cloudflare" {
		t.Errorf("manifest stack = %q", m.Stack)
	}

	plain := t.TempDir()
	opts, _ = testOpts(t, plain)
	mustRun(t, opts)
	if !strings.Contains(read(t, filepath.Join(plain, ManifestFile)), `"stack": ""`) {
		t.Errorf("an install without a stack should record an empty stack, got:\n%s", read(t, filepath.Join(plain, ManifestFile)))
	}
}

func TestStackMiseTomlAddsNodeAndPnpm(t *testing.T) {
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	mustRun(t, opts)
	miseToml := read(t, filepath.Join(dir, "mise.toml"))
	template, err := fs.ReadFile(unslop.Template(), "mise.toml")
	if err != nil {
		t.Fatal(err)
	}
	template, _ = pinUnslop(template, opts.Version)
	for _, line := range strings.Split(string(template), "\n") {
		if strings.Contains(line, "= ") && !strings.Contains(miseToml, line) {
			t.Errorf("stack mise.toml is missing the template's %q", line)
		}
	}
	for _, tool := range []string{"node = ", "pnpm = "} {
		if !strings.Contains(miseToml, tool) {
			t.Errorf("stack mise.toml is missing %s", tool)
		}
	}
}

func TestMiseTomlPinsTheReleaseDoingTheInstall(t *testing.T) {
	for _, stack := range []bool{false, true} {
		dir := t.TempDir()
		opts, out := testOpts(t, dir)
		if stack {
			opts, out = stackOpts(t, dir)
		}
		opts.Version = "v1.2.3"
		mustRun(t, opts)
		miseToml := read(t, filepath.Join(dir, "mise.toml"))
		if !strings.Contains(miseToml, `"github:echjosc/unslop" = "1.2.3"`) || strings.Contains(miseToml, "UNSLOP_VERSION") {
			t.Errorf("stack %v: mise.toml should pin unslop 1.2.3:\n%s", stack, miseToml)
		}
		if strings.Contains(out.String(), "development build") {
			t.Errorf("stack %v: a release install warned about a development build:\n%s", stack, out)
		}
	}
}

func TestDevelopmentBuildPinsNoUnslopAndSaysSo(t *testing.T) {
	for _, version := range []string{"dev", "v0.3.1-0.20261201120000-abcdef123456"} {
		dir := t.TempDir()
		opts, out := testOpts(t, dir)
		opts.Version = version
		mustRun(t, opts)
		miseToml := read(t, filepath.Join(dir, "mise.toml"))
		if strings.Contains(miseToml, "echjosc/unslop") || strings.Contains(miseToml, "UNSLOP_VERSION") {
			t.Errorf("%s: mise.toml should not pin unslop:\n%s", version, miseToml)
		}
		if !strings.Contains(out.String(), version+" is a development build, so mise.toml doesn't pin unslop") {
			t.Errorf("%s: output should say unslop isn't pinned:\n%s", version, out)
		}
	}
}

func TestStackExistingRecipesAreNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	writeRepoFile(t, dir, ".unslop/recipes.just", "mine:\n")
	opts, _ := stackOpts(t, dir)
	mustRun(t, opts)
	if got := read(t, filepath.Join(dir, ".unslop/recipes.just")); got != "mine:\n" {
		t.Errorf(".unslop/recipes.just was changed to %q", got)
	}
	if got := read(t, filepath.Join(dir, ".unslop/recipes.just.unslop-new")); got != stackRecipes(t) {
		t.Error(".unslop/recipes.just.unslop-new should be the stack's recipes")
	}
}

// Vitest crashed on a fresh scaffold because it loaded vite.config.ts and its
// Cloudflare plugin. The stack ships a vitest.config.ts without that plugin.
func TestStackInstallsVitestConfig(t *testing.T) {
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	mustRun(t, opts)
	got := read(t, filepath.Join(dir, "vitest.config.ts"))
	if got != stackFile(t, "vitest.config.ts") {
		t.Error("vitest.config.ts should be the stack's")
	}
	if strings.Contains(got, "cloudflare(") {
		t.Error("vitest.config.ts must not load the Cloudflare plugin")
	}
}

func TestStackExistingVitestConfigIsNeverOverwritten(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "vitest.config.ts"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts, _ := stackOpts(t, dir)
	mustRun(t, opts)
	if got := read(t, filepath.Join(dir, "vitest.config.ts")); got != "mine\n" {
		t.Errorf("vitest.config.ts was changed to %q", got)
	}
	if got := read(t, filepath.Join(dir, "vitest.config.ts.unslop-new")); got != stackFile(t, "vitest.config.ts") {
		t.Error("vitest.config.ts.unslop-new should be the stack's vitest.config.ts")
	}
}

func TestStackInitAdoptsIdenticalFiles(t *testing.T) {
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	mustRun(t, opts)
	forgetInstall(t, dir)
	res := mustRun(t, opts)
	if res.Added != 0 || res.Merge != 0 {
		t.Errorf("rerun = %+v, want everything same", res)
	}
}

func TestLiteWithStack(t *testing.T) {
	dir := t.TempDir()
	opts, out := stackOpts(t, dir)
	opts.Lite = true

	opts.DryRun = true
	res := mustRun(t, opts)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("dry run wrote %d entries", len(entries))
	}
	if res.Added != len(liteFiles) {
		t.Errorf("dry run reported %d to add, want %d", res.Added, len(liteFiles))
	}

	opts.DryRun = false
	out.Reset()
	mustRun(t, opts)
	if got := len(installedFiles(t, dir)); got != len(liteFiles) {
		t.Errorf("installed %d files, want %d", got, len(liteFiles))
	}
	if read(t, filepath.Join(dir, ".unslop/recipes.just")) != stackRecipes(t) {
		t.Error(".unslop/recipes.just should be the stack's")
	}
	if strings.Contains(out.String(), "Implement the five recipes") || strings.Contains(out.String(), "mise.toml") {
		t.Errorf("next steps should skip recipes and mise.toml:\n%s", out)
	}
}

// --- mise --------------------------------------------------------------------

func TestToolsRunMiseInstallWhenMiseTomlIsNew(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mise, log := fakeMise(t)
	t.Setenv("UNSLOP_MISE", mise)
	opts.Tools = true
	mustRun(t, opts)
	if got := read(t, log); !strings.Contains(got, "install") {
		t.Errorf("mise calls = %q, want install", got)
	}
}

func TestToolsSkipWhenMiseTomlExisted(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mise.toml"), []byte("[tools]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts, out := testOpts(t, dir)
	mise, log := fakeMise(t)
	t.Setenv("UNSLOP_MISE", mise)
	opts.Tools = true
	mustRun(t, opts)
	if _, err := os.Stat(log); err == nil {
		t.Errorf("mise should not run for an existing mise.toml, calls: %q", read(t, log))
	}
	if !strings.Contains(out.String(), "your mise.toml differs") {
		t.Error("should explain why mise install was skipped")
	}
}

func TestToolsRerunWithUnchangedMiseToml(t *testing.T) {
	dir := t.TempDir()
	opts, out := testOpts(t, dir)
	mise, log := fakeMise(t)
	t.Setenv("UNSLOP_MISE", mise)
	opts.Tools = true
	mustRun(t, opts)
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	forgetInstall(t, dir)
	out.Reset()
	mustRun(t, opts)
	if _, err := os.Stat(log); err == nil {
		t.Error("rerun should not run mise again")
	}
	if !strings.Contains(out.String(), "mise.toml unchanged") {
		t.Errorf("rerun should say mise.toml is unchanged, got:\n%s", out)
	}
}

func TestToolsNeverRunInDryRun(t *testing.T) {
	dir := t.TempDir()
	opts, out := testOpts(t, dir)
	mise, log := fakeMise(t)
	t.Setenv("UNSLOP_MISE", mise)
	opts.Tools = true
	opts.DryRun = true
	mustRun(t, opts)
	if _, err := os.Stat(log); err == nil {
		t.Error("mise must not run in a dry run")
	}
	if !strings.Contains(out.String(), "would run: mise install") {
		t.Error("dry run should say it would run mise install")
	}
}

func TestToolsMissingMiseIsNotFatal(t *testing.T) {
	dir := t.TempDir()
	opts, out := testOpts(t, dir) // UNSLOP_MISE="" means no mise
	opts.Tools = true
	mustRun(t, opts)
	if !strings.Contains(out.String(), "mise isn't installed") {
		t.Error("should explain that mise is missing")
	}
}

// --- Spec Kit ----------------------------------------------------------------

func TestNoSpecKitSkipsIt(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
	mustRun(t, opts) // SpecKit is false in testOpts
	if isDir(filepath.Join(dir, ".specify")) {
		t.Error("--no-speckit must not create .specify/")
	}
}

func TestSpecKitMissingIsNotFatal(t *testing.T) {
	dir := t.TempDir()
	opts, out := testOpts(t, dir) // UNSLOP_SPECIFY="" means not installed
	opts.SpecKit = true
	res := mustRun(t, opts)
	if !res.SpecKitSkipped {
		t.Error("expected SpecKitSkipped")
	}
	for _, want := range []string{"speckit SKIPPED", "specify init --here --integration claude", "run 'unslop update' to install the unslop constitution"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Error("the rest of the harness should still be installed")
	}
}

func TestSpecKitInstallsConstitution(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
	opts.SpecKit = true
	mustRun(t, opts)

	c := read(t, filepath.Join(dir, ".specify/memory/constitution.md"))
	if !strings.Contains(c, "follows the unslop method") {
		t.Error("constitution was not replaced with the unslop one")
	}
	if strings.Contains(c, "TODO(RATIFICATION_DATE)") || !strings.Contains(c, "2026-12-18") {
		t.Error("ratification date was not filled in")
	}
}

func TestSpecKitRerunKeepsConstitution(t *testing.T) {
	dir := t.TempDir()
	opts, out := testOpts(t, dir)
	t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
	opts.SpecKit = true
	mustRun(t, opts)

	// A later day: the date line differs, which must not count as a change.
	opts.Now = func() time.Time { return time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) }
	forgetInstall(t, dir)
	out.Reset()
	mustRun(t, opts)
	if !strings.Contains(out.String(), "constitution already up to date") {
		t.Errorf("rerun on a later day should be up to date, got:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".specify/memory/constitution.md.unslop-new")); err == nil {
		t.Error("rerun on a later day must not create constitution.md.unslop-new")
	}
}

func TestSpecKitCustomConstitutionIsKept(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".specify/memory/constitution.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# My own principles\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opts, _ := testOpts(t, dir)
	opts.SpecKit = true
	mustRun(t, opts)
	if got := read(t, path); got != "# My own principles\n" {
		t.Error("a customized constitution must not be overwritten")
	}
	if _, err := os.Stat(path + ".unslop-new"); err != nil {
		t.Error("expected constitution.md.unslop-new")
	}
}

func TestSpecKitLeavesHarnessFilesAlone(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
	opts.SpecKit = true
	mustRun(t, opts)
	for _, f := range []string{"AGENTS.md", ".claude/settings.json"} {
		want, _ := fs.ReadFile(unslop.Template(), f)
		if got := read(t, filepath.Join(dir, f)); got != string(want) {
			t.Errorf("%s changed during Spec Kit setup", f)
		}
	}
}

// With the real Spec Kit installed (just setup does that), check it end to end.
func TestSpecKitReal(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	if _, err := exec.LookPath("specify"); err != nil {
		t.Skip("specify not installed (just setup installs it)")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	opts, _ := testOpts(t, dir)
	os.Unsetenv("UNSLOP_SPECIFY") // use the real one from PATH
	opts.SpecKit = true
	mustRun(t, opts)
	if !isDir(filepath.Join(dir, ".specify")) {
		t.Fatal("expected .specify/")
	}
	if !strings.Contains(read(t, filepath.Join(dir, ".specify/memory/constitution.md")), "follows the unslop method") {
		t.Error("expected the unslop constitution")
	}
}

// Claude Code ignores a project's allow rules until the folder is trusted, so
// a fresh install that doesn't say so looks like its permissions are broken.
func TestNextStepsSayToTrustTheFolder(t *testing.T) {
	for _, lite := range []bool{false, true} {
		opts, out := testOpts(t, t.TempDir())
		opts.Lite = lite
		mustRun(t, opts)
		if !strings.Contains(out.String(), "Open Claude Code here and trust the folder") {
			t.Errorf("lite=%v: next steps should say to trust the folder:\n%s", lite, out)
		}
	}
}
