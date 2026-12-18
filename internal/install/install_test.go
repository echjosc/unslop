package install

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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

func TestRerunIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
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
	for _, want := range []string{"speckit SKIPPED", "run 'unslop init' again"} {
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
