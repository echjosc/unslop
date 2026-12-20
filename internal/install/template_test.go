package install

import (
	"encoding/json"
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
	for _, recipe := range []string{"dev", "reset", "fix", "test", "check-fast", "check"} {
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
	for _, recipe := range []string{"setup", "dev", "reset", "fix", "test", "check-fast", "check"} {
		if !slices.Contains(recipes, recipe) {
			t.Errorf("stack Justfile is missing recipe %s, has %v", recipe, recipes)
		}
	}
}

// stackRun is one recipe run with fake pnpm and mise that log their arguments.
// The fake `pnpm vitest list` prints the *.test.ts files in the repo, like Vitest.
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
		if tool == "pnpm" {
			script += "if [ \"$1 $2\" = \"vitest list\" ]; then find . -name '*.test.ts' -not -path './node_modules/*'; fi\n"
		}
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

func TestStackSetupGeneratesWranglerTypes(t *testing.T) {
	requireTools(t, "bash", "just")
	if run := mustRunStackRecipe(t, installStack(t, true), "setup"); run.pnpm != "install\nwrangler types\n" {
		t.Errorf("setup ran pnpm %q, want install then wrangler types", run.pnpm)
	}
}

func writeRepoFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStackMigratesOnlyWithD1AndMigrations(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	const setup = "install\nwrangler types\n"
	const migrate = "wrangler d1 migrations apply DB --local\n"

	if run := mustRunStackRecipe(t, dir, "setup"); run.pnpm != setup {
		t.Errorf("setup without wrangler.jsonc ran pnpm %q, want no migrations", run.pnpm)
	}
	writeRepoFile(t, dir, "wrangler.jsonc", `{ "name": "app" }`)
	if run := mustRunStackRecipe(t, dir, "setup"); run.pnpm != setup {
		t.Errorf("setup without a D1 database ran pnpm %q, want no migrations", run.pnpm)
	}
	// A new project declares D1 before writing its first migration, and
	// migrating then failed setup because migrations/ didn't exist.
	writeRepoFile(t, dir, "wrangler.jsonc", `{ "d1_databases": [{ "binding": "DB" }] }`)
	if run := mustRunStackRecipe(t, dir, "setup"); run.pnpm != setup {
		t.Errorf("setup with D1 but no migrations/ ran pnpm %q, want no migrations", run.pnpm)
	}
	writeRepoFile(t, dir, "migrations/0001_init.sql", "")
	if run := mustRunStackRecipe(t, dir, "setup"); run.pnpm != setup+migrate {
		t.Errorf("setup with D1 and migrations/ ran pnpm %q", run.pnpm)
	}
	state := filepath.Join(dir, ".wrangler/state/v3")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if run := mustRunStackRecipe(t, dir, "reset"); run.pnpm != migrate {
		t.Errorf("reset ran pnpm %q, want only migrations", run.pnpm)
	}
	if isDir(state) {
		t.Error("reset should remove .wrangler/state")
	}
}

func TestStackD1BindingIsAVariable(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	if !strings.Contains(read(t, filepath.Join(dir, ".unslop/recipes.just")), `d1_binding := "DB"`) {
		t.Fatal(`.unslop/recipes.just should declare d1_binding := "DB"`)
	}
	// The project sets it in its own Justfile, which overrides the import.
	writeRepoFile(t, dir, "Justfile", read(t, filepath.Join(dir, "Justfile"))+"d1_binding := \"MAIN\"\n")
	writeRepoFile(t, dir, "wrangler.jsonc", `{ "d1_databases": [] }`)
	writeRepoFile(t, dir, "migrations/0001_init.sql", "")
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

// Every check-fast regenerates the route tree before tsc: a new route file
// isn't in src/routeTree.gen.ts until it's regenerated, so tsc failed on it.
const checkFastBeforeTests = "biome check\nvite build --logLevel warn\ntsc --noEmit\n"

func TestStackCheckFastSkipsMissingVitestVisibly(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	run := mustRunStackRecipe(t, dir, "check-fast")
	if run.pnpm != checkFastBeforeTests {
		t.Errorf("check-fast without Vitest ran pnpm %q", run.pnpm)
	}
	if !strings.Contains(run.output, "Vitest isn't installed, so check-fast skipped unit tests") {
		t.Errorf("check-fast should say it skipped Vitest, got:\n%s", run.output)
	}

	installVitest(t, dir)
	writeRepoFile(t, dir, "src/example.test.ts", "")
	if run := mustRunStackRecipe(t, dir, "check-fast"); run.pnpm != checkFastBeforeTests+"vitest list --filesOnly\nvitest run\n" {
		t.Errorf("check-fast with Vitest ran pnpm %q", run.pnpm)
	}
}

const noTestsMessage = "unslop: no tests yet: the first feature should add them."

func TestStackCheckFastFailsClearlyWithNoTests(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	installVitest(t, dir)
	for _, recipe := range []string{"check-fast", "check", "test"} {
		run := runStackRecipe(t, dir, recipe)
		if run.err == nil {
			t.Errorf("%s must fail while there are no test files", recipe)
		}
		if !strings.Contains(run.output, noTestsMessage) {
			t.Errorf("%s should say there are no tests yet, got:\n%s", recipe, run.output)
		}
		if strings.Contains(run.pnpm, "vitest run") {
			t.Errorf("%s should stop before running Vitest, ran pnpm %q", recipe, run.pnpm)
		}
	}
}

// `just` is allow-listed for agents, so an argument passed through fix or test
// to Biome or Vitest could load arbitrary config.
func TestFixAndTestTakeNoArguments(t *testing.T) {
	requireTools(t, "just")
	for name, dir := range map[string]string{"template": installInto(t), "stack": installStack(t, true)} {
		cmd := exec.Command("just", "--dump", "--dump-format", "json")
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: just --dump: %v", name, err)
		}
		var dump struct {
			Recipes map[string]struct {
				Parameters []json.RawMessage `json:"parameters"`
			} `json:"recipes"`
		}
		if err := json.Unmarshal(out, &dump); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, recipe := range []string{"fix", "test", "_unslop-fix", "_unslop-test"} {
			r, ok := dump.Recipes[recipe]
			if !ok {
				t.Errorf("%s has no recipe %s", name, recipe)
			} else if len(r.Parameters) != 0 {
				t.Errorf("%s recipe %s takes %d parameters, want none", name, recipe, len(r.Parameters))
			}
		}
	}
}

func TestStackFixAppliesOnlySafeFixes(t *testing.T) {
	requireTools(t, "bash", "just")
	if run := mustRunStackRecipe(t, installStack(t, true), "fix"); run.pnpm != "biome check --write\n" {
		t.Errorf("fix ran pnpm %q, want only Biome's safe fixes", run.pnpm)
	}
}

func TestStackTestRunsVitestVerbosely(t *testing.T) {
	requireTools(t, "bash", "just")
	dir := installStack(t, true)
	run := runStackRecipe(t, dir, "test")
	if run.err == nil {
		t.Error("test must fail while Vitest isn't installed")
	}
	if !strings.Contains(run.output, "Add it with: pnpm add -D vitest") {
		t.Errorf("test should say how to add Vitest, got:\n%s", run.output)
	}

	installVitest(t, dir)
	writeRepoFile(t, dir, "src/example.test.ts", "")
	if run := mustRunStackRecipe(t, dir, "test"); run.pnpm != "vitest list --filesOnly\nvitest run --reporter=verbose\n" {
		t.Errorf("test ran pnpm %q, want only the verbose unit tests", run.pnpm)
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

	installVitest(t, dir)
	writeRepoFile(t, dir, "src/example.test.ts", "")
	// check-fast's vite build is the build, so check doesn't build again.
	want := checkFastBeforeTests + "vitest list --filesOnly\nvitest run\n"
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

// useInstalledRecipes gives the repo a fresh install's Justfile and
// .unslop/recipes.just, so check-fast is unslop's placeholder.
func (r *hookRepo) useInstalledRecipes() {
	r.t.Helper()
	installed := filepath.Dir(filepath.Dir(filepath.Dir(r.hook)))
	for _, rel := range []string{"Justfile", ".unslop/recipes.just"} {
		writeRepoFile(r.t, r.dir, rel, read(r.t, filepath.Join(installed, rel)))
	}
}

// A fresh install's check-fast only depends on _unslop-check-fast, and the
// placeholder is in that recipe's body. The hook used to look for _todo in
// check-fast alone, which would miss it and block every stop.
func TestHookSkipsPlaceholderCheckFast(t *testing.T) {
	r := newHookRepo(t)
	r.useInstalledRecipes()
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

// The hook follows check-fast's dependencies through the Justfile's overrides:
// it skips only while unslop's placeholder would still run.
func TestHookFollowsJustfileOverridesOfCheckFast(t *testing.T) {
	for name, tc := range map[string]struct {
		override string
		skipped  bool
	}{
		"check-fast replaced":            {override: "check-fast:\n    @exit 1\n", skipped: false},
		"_unslop-check-fast replaced":    {override: "_unslop-check-fast:\n    @exit 1\n", skipped: false},
		"steps added to the placeholder": {override: "check-fast: _unslop-check-fast\n    @exit 1\n", skipped: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHookRepo(t)
			r.useInstalledRecipes()
			r.write("Justfile", read(t, filepath.Join(r.dir, "Justfile"))+tc.override)
			r.write("f.txt", "changed\n")
			code, stderr := r.stop()
			if tc.skipped {
				if code != 0 || !strings.Contains(stderr, "isn't implemented yet") {
					t.Errorf("exit %d, stderr %q: unslop's placeholder still runs, so the hook should skip", code, stderr)
				}
				return
			}
			if code != 2 || !strings.Contains(stderr, "just check-fast failed") {
				t.Errorf("exit %d, stderr %q: want the implemented check-fast to run and block", code, stderr)
			}
		})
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

// notSecretFiles look like secret files but aren't: env.example and
// example.dev.vars are the names for committed example files.
var notSecretFiles = []string{".envrc", "app/env.ts", "env.example", "app/example.dev.vars"}

// commitSecretFiles commits files whose names mark them as holding secrets,
// plus notSecretFiles, and returns the ones that do.
func (r *hookRepo) commitSecretFiles() []string {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Join(r.dir, "app"), 0o755); err != nil {
		r.t.Fatal(err)
	}
	secrets := []string{".env", "app/.env.local", ".dev.vars", "app/.dev.vars.staging"}
	for _, name := range append(slices.Clone(notSecretFiles), secrets...) {
		r.write(name, "made-up\n")
	}
	r.git("add", "-A")
	r.git("commit", "-qm", "secrets")
	return secrets
}

// The agent can't untrack files or rotate secrets, so blocking would only burn
// its retries; CI is the hard gate.
func TestHookWarnsWhileGitTracksSecretFiles(t *testing.T) {
	r := newHookRepo(t)
	r.setCheckFast(true)
	secrets := r.commitSecretFiles()

	code, stderr := r.stop()
	if code != 0 {
		t.Fatalf("exit %d, want 0: tracked secrets warn, they don't block", code)
	}
	for _, want := range []string{"git tracks files that hold secrets", "rename it to env.example (or example.dev.vars)"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("should say %q, got: %s", want, stderr)
		}
	}
	for _, name := range secrets {
		if !strings.Contains(stderr, name+"\n") {
			t.Errorf("should list %s, got: %s", name, stderr)
		}
	}
	for _, name := range notSecretFiles {
		if strings.Contains(stderr, name+"\n") {
			t.Errorf("%s doesn't hold secrets and shouldn't be listed, got: %s", name, stderr)
		}
	}
	entries, _ := os.ReadDir(r.tmp)
	if len(entries) != 0 {
		t.Errorf("a warning must not count as a failed attempt, found %d counter files", len(entries))
	}
}

func TestHookStillBlocksOnCheckFastWhileGitTracksSecretFiles(t *testing.T) {
	r := newHookRepo(t)
	r.commitSecretFiles()
	r.write("f.txt", "changed\n")

	code, stderr := r.stop()
	if code != 2 {
		t.Fatalf("exit %d, want 2 while check-fast fails", code)
	}
	if !strings.Contains(stderr, "git tracks files that hold secrets") || !strings.Contains(stderr, "check-fast failed (attempt 1 of 3)") {
		t.Errorf("should warn about secrets and report check-fast, got: %s", stderr)
	}
}

func TestHookIgnoresUntrackedSecretFiles(t *testing.T) {
	r := newHookRepo(t)
	r.setCheckFast(true)
	r.write(".gitignore", ".env\n")
	r.write(".env", "made-up\n")
	r.write(".dev.vars", "made-up\n")

	code, stderr := r.stop()
	if code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if strings.Contains(stderr, "secrets") {
		t.Errorf("shouldn't warn while git doesn't track them, got: %s", stderr)
	}
}

// ciStepScript returns the run script of the named step in an installed workflow.
func ciStepScript(t *testing.T, workflow, step string) string {
	t.Helper()
	b, err := os.ReadFile(workflow)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	start := slices.IndexFunc(lines, func(line string) bool {
		return strings.TrimSpace(line) == "- name: "+step
	})
	if start < 0 || start+1 >= len(lines) || strings.TrimSpace(lines[start+1]) != "run: |" {
		t.Fatalf("%s has no step %q with a `run: |` block", workflow, step)
	}
	runIndent := len(lines[start+1]) - len(strings.TrimLeft(lines[start+1], " "))
	var script []string
	for _, line := range lines[start+2:] {
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if strings.TrimSpace(line) != "" && indent <= runIndent {
			break
		}
		script = append(script, strings.TrimPrefix(line, strings.Repeat(" ", runIndent+2)))
	}
	return strings.Join(script, "\n")
}

// runCIStep runs the step's script in the repo the way GitHub Actions runs a bash step.
func (r *hookRepo) runCIStep(step string) (int, string) {
	r.t.Helper()
	installed := filepath.Dir(filepath.Dir(filepath.Dir(r.hook)))
	script := filepath.Join(r.tmp, "step.sh")
	if err := os.WriteFile(script, []byte(ciStepScript(r.t, filepath.Join(installed, ".github/workflows/check.yml"), step)), 0o644); err != nil {
		r.t.Fatal(err)
	}
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", script)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if exitErr, ok := err.(*exec.ExitError); ok {
		return exitErr.ExitCode(), string(out)
	} else if err != nil {
		r.t.Fatalf("running CI step: %v", err)
	}
	return 0, string(out)
}

func TestCIFailsWhenGitTracksSecretFiles(t *testing.T) {
	r := newHookRepo(t)
	r.write(".env", "made-up\n")
	if code, out := r.runCIStep("No secret files in git"); code != 0 {
		t.Fatalf("exit %d, want 0 while git doesn't track .env: %s", code, out)
	}

	secrets := r.commitSecretFiles()
	code, out := r.runCIStep("No secret files in git")
	if code == 0 {
		t.Fatalf("exit 0, want a failure while git tracks %v", secrets)
	}
	for _, want := range []string{"git tracks files that hold secrets:", "rename it to env.example (or example.dev.vars)"} {
		if !strings.Contains(out, want) {
			t.Errorf("should say %q, got: %s", want, out)
		}
	}
	for _, name := range secrets {
		if !strings.Contains(out, name+"\n") {
			t.Errorf("should list %s, got: %s", name, out)
		}
	}
	for _, name := range notSecretFiles {
		if strings.Contains(out, name+"\n") {
			t.Errorf("%s doesn't hold secrets and shouldn't be listed, got: %s", name, out)
		}
	}
}
