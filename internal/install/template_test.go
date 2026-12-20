package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// These tests run the installed harness itself: the Justfile and the Stop hook.
// They need bash, git, jq and just, which `just setup` installs.

func requireTools(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed (just setup installs it)", tool)
		}
	}
}

func installInto(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	return dir
}

func TestTemplateJustfileFailsLoudly(t *testing.T) {
	requireTools(t, "just")
	dir := installInto(t)
	for _, recipe := range []string{"dev", "reset", "check-fast", "check"} {
		cmd := exec.Command("just", recipe)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("just %s should fail until implemented", recipe)
		}
		if !strings.Contains(string(out), "not implemented yet") {
			t.Errorf("just %s should say it's not implemented, got: %s", recipe, out)
		}
	}
}

func TestStackJustfileHasEveryRecipe(t *testing.T) {
	requireTools(t, "just")
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	opts.Lite = true
	mustRun(t, opts)
	cmd := exec.Command("just", "--summary")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("just --summary: %v %s", err, out)
	}
	recipes := strings.Fields(string(out))
	for _, recipe := range []string{"setup", "dev", "reset", "check-fast", "check"} {
		if !slices.Contains(recipes, recipe) {
			t.Errorf("stack Justfile is missing recipe %s, has %v", recipe, recipes)
		}
	}
}

// stackRun is one recipe run with fake pnpm and mise that log their arguments.
type stackRun struct {
	pnpm, mise, output string
	err                error
}

func runStackRecipe(t *testing.T, dir, recipe string) stackRun {
	t.Helper()
	logs := t.TempDir()
	bin := t.TempDir()
	for _, tool := range []string{"pnpm", "mise"} {
		script := "#!/usr/bin/env bash\necho \"$*\" >> \"" + filepath.Join(logs, tool) + "\"\n"
		if err := os.WriteFile(filepath.Join(bin, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("just", recipe)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	logged := func(tool string) string {
		b, _ := os.ReadFile(filepath.Join(logs, tool)) // missing means the tool never ran
		return string(b)
	}
	return stackRun{pnpm: logged("pnpm"), mise: logged("mise"), output: string(out), err: err}
}

func installStack(t *testing.T, lite bool) string {
	t.Helper()
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	opts.Lite = lite
	mustRun(t, opts)
	return dir
}

func mustRunStackRecipe(t *testing.T, dir, recipe string) stackRun {
	t.Helper()
	run := runStackRecipe(t, dir, recipe)
	if run.err != nil {
		t.Fatalf("just %s: %v\n%s", recipe, run.err, run.output)
	}
	return run
}

func TestStackSetupRunsMiseOnlyWithMiseToml(t *testing.T) {
	requireTools(t, "bash", "just")
	if run := mustRunStackRecipe(t, installStack(t, false), "setup"); run.mise != "install\n" {
		t.Errorf("setup with mise.toml ran mise %q, want install", run.mise)
	}
	if run := mustRunStackRecipe(t, installStack(t, true), "setup"); run.mise != "" {
		t.Errorf("setup without mise.toml (lite) ran mise %q", run.mise)
	}
}

func TestStackMigratesOnlyWithD1(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	const migrate = "wrangler d1 migrations apply DB --local"

	if run := mustRunStackRecipe(t, dir, "setup"); run.pnpm != "install\n" {
		t.Errorf("setup without wrangler.jsonc ran pnpm %q, want only install", run.pnpm)
	}
	if err := os.WriteFile(filepath.Join(dir, "wrangler.jsonc"), []byte(`{ "name": "app" }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if run := mustRunStackRecipe(t, dir, "setup"); strings.Contains(run.pnpm, migrate) {
		t.Errorf("setup without a D1 database ran migrations: %q", run.pnpm)
	}
	if err := os.WriteFile(filepath.Join(dir, "wrangler.jsonc"), []byte(`{ "d1_databases": [{ "binding": "DB" }] }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if run := mustRunStackRecipe(t, dir, "setup"); run.pnpm != "install\n"+migrate+"\n" {
		t.Errorf("setup with D1 ran pnpm %q", run.pnpm)
	}
	state := filepath.Join(dir, ".wrangler/state/v3")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if run := mustRunStackRecipe(t, dir, "reset"); run.pnpm != migrate+"\n" {
		t.Errorf("reset ran pnpm %q, want only migrations", run.pnpm)
	}
	if isDir(state) {
		t.Error("reset should remove .wrangler/state")
	}
}

func TestStackD1BindingIsAVariable(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	justfile := filepath.Join(dir, "Justfile")
	content := read(t, justfile)
	if !strings.Contains(content, `d1_binding := "DB"`) {
		t.Fatal(`Justfile should declare d1_binding := "DB"`)
	}
	if err := os.WriteFile(justfile, []byte(strings.Replace(content, `d1_binding := "DB"`, `d1_binding := "MAIN"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "wrangler.jsonc"), []byte(`{ "d1_databases": [] }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if run := mustRunStackRecipe(t, dir, "reset"); run.pnpm != "wrangler d1 migrations apply MAIN --local\n" {
		t.Errorf("reset ran pnpm %q, want the binding from d1_binding", run.pnpm)
	}
}

func installVitest(t *testing.T, dir string) {
	t.Helper()
	vitest := filepath.Join(dir, "node_modules/.bin/vitest")
	if err := os.MkdirAll(filepath.Dir(vitest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vitest, nil, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestStackCheckFastSkipsMissingVitestVisibly(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	run := mustRunStackRecipe(t, dir, "check-fast")
	if run.pnpm != "biome check\ntsc --noEmit\n" {
		t.Errorf("check-fast without Vitest ran pnpm %q", run.pnpm)
	}
	if !strings.Contains(run.output, "Vitest isn't installed, so check-fast skipped unit tests") {
		t.Errorf("check-fast should say it skipped Vitest, got:\n%s", run.output)
	}

	installVitest(t, dir)
	if run := mustRunStackRecipe(t, dir, "check-fast"); run.pnpm != "biome check\ntsc --noEmit\nvitest run\n" {
		t.Errorf("check-fast with Vitest ran pnpm %q", run.pnpm)
	}
}

func TestStackCheckRequiresVitest(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	run := runStackRecipe(t, dir, "check")
	if run.err == nil {
		t.Error("check must fail while Vitest isn't installed")
	}
	if !strings.Contains(run.output, "Add it with: pnpm add -D vitest") {
		t.Errorf("check should say how to add Vitest, got:\n%s", run.output)
	}
	if strings.Contains(run.pnpm, "build") {
		t.Error("check should fail before building")
	}

	installVitest(t, dir)
	want := "biome check\ntsc --noEmit\nvitest run\nbuild\n"
	if run := mustRunStackRecipe(t, dir, "check"); run.pnpm != want {
		t.Errorf("check with Vitest ran pnpm %q, want %q", run.pnpm, want)
	}
}

// hookRepo is a scratch git repo with the installed Stop hook and a Justfile
// whose check-fast result the test controls.
type hookRepo struct {
	t       *testing.T
	dir     string
	hook    string
	tmp     string
	session string
}

func newHookRepo(t *testing.T) *hookRepo {
	t.Helper()
	requireTools(t, "bash", "git", "jq", "just")
	installed := installInto(t)
	dir := t.TempDir()
	r := &hookRepo{
		t:       t,
		dir:     dir,
		hook:    filepath.Join(installed, ".claude/hooks/check-on-stop.sh"),
		tmp:     t.TempDir(),
		session: "unslop-test-" + filepath.Base(dir),
	}
	r.git("init", "-q")
	r.git("config", "user.email", "t@example.com")
	r.git("config", "user.name", "t")
	r.write("f.txt", "start\n")
	r.setCheckFast(false)
	r.git("add", "-A")
	r.git("commit", "-qm", "init")
	return r
}

func (r *hookRepo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (r *hookRepo) write(name, content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *hookRepo) setCheckFast(pass bool) {
	code := "1"
	if pass {
		code = "0"
	}
	r.write("Justfile", "check-fast:\n    @exit "+code+"\n")
}

// stop runs the hook the way Claude Code does and returns its exit code and stderr.
func (r *hookRepo) stop() (int, string) {
	r.t.Helper()
	cmd := exec.Command(r.hook)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "CLAUDE_PROJECT_DIR="+r.dir, "TMPDIR="+r.tmp)
	cmd.Stdin = strings.NewReader(`{"session_id":"` + r.session + `"}`)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	if exitErr, ok := err.(*exec.ExitError); ok {
		return exitErr.ExitCode(), stderr.String()
	} else if err != nil {
		r.t.Fatalf("running hook: %v", err)
	}
	return 0, stderr.String()
}

func TestHookAllowsStopWithNoChanges(t *testing.T) {
	r := newHookRepo(t)
	if code, _ := r.stop(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
}

func TestHookSkipsPlaceholderCheckFast(t *testing.T) {
	r := newHookRepo(t)
	justfile, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(r.hook))), "Justfile"))
	if err != nil {
		t.Fatal(err)
	}
	r.write("Justfile", string(justfile))
	r.write("f.txt", "changed\n")

	for attempt := 1; attempt <= 2; attempt++ {
		code, stderr := r.stop()
		if code != 0 {
			t.Fatalf("attempt %d: exit %d, want 0 while check-fast is a placeholder", attempt, code)
		}
		if !strings.Contains(stderr, "isn't implemented yet") {
			t.Errorf("should say why it skipped, got: %s", stderr)
		}
	}
	entries, _ := os.ReadDir(r.tmp)
	if len(entries) != 0 {
		t.Errorf("a skip must not count as a failed attempt, found %d counter files", len(entries))
	}
}

func TestHookBlocksWhileCheckFastFails(t *testing.T) {
	r := newHookRepo(t)
	r.write("f.txt", "changed\n")

	code, stderr := r.stop()
	if code != 2 {
		t.Fatalf("attempt 1: exit %d, want 2", code)
	}
	if !strings.Contains(stderr, "check-fast failed (attempt 1 of 3)") {
		t.Errorf("should tell the agent why, got: %s", stderr)
	}
	for attempt := 2; attempt <= 3; attempt++ {
		if code, _ := r.stop(); code != 2 {
			t.Errorf("attempt %d: exit %d, want 2", attempt, code)
		}
	}
	if code, _ := r.stop(); code != 0 {
		t.Errorf("after 3 attempts the agent must be able to stop, got exit %d", code)
	}
}

func TestHookAllowsStopWhenCheckFastPasses(t *testing.T) {
	r := newHookRepo(t)
	r.write("f.txt", "changed\n")
	r.setCheckFast(true)
	if code, _ := r.stop(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
}

// Guards against burning all three attempts on spec-only work when check-fast
// fails for a reason unrelated to the change.
func TestHookSkipsCheckFastWhenOnlyDocsChanged(t *testing.T) {
	r := newHookRepo(t)
	for _, dir := range []string{"specs/001-trip", ".specify/memory", "docs"} {
		if err := os.MkdirAll(filepath.Join(r.dir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.write("specs/001-trip/tasks.txt", "tasks\n")
	r.write(".specify/memory/constitution.txt", "rules\n")
	r.write("docs/diagram.svg", "<svg/>\n")
	r.write("README.md", "readme\n")
	r.git("add", "README.md")

	code, stderr := r.stop()
	if code != 0 {
		t.Fatalf("exit %d, want 0 when only docs and specs changed", code)
	}
	if !strings.Contains(stderr, "only docs and specs changed") {
		t.Errorf("should say why it skipped, got: %s", stderr)
	}
	entries, _ := os.ReadDir(r.tmp)
	if len(entries) != 0 {
		t.Errorf("a skip must not count as a failed attempt, found %d counter files", len(entries))
	}
}

func TestHookRunsCheckFastWhenDocsAndCodeChanged(t *testing.T) {
	r := newHookRepo(t)
	r.write("README.md", "readme\n")
	r.write("main.go", "package main\n")

	code, stderr := r.stop()
	if code != 2 {
		t.Fatalf("exit %d, want 2 when code changed alongside docs", code)
	}
	if !strings.Contains(stderr, "check-fast failed (attempt 1 of 3)") {
		t.Errorf("should run check-fast, got: %s", stderr)
	}
}
