package install

import (
	"os"
	"os/exec"
	"path/filepath"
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
