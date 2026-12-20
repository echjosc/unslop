package install

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests run the installed devserver.sh against a fake dev server: this
// test binary, re-run with UNSLOP_FAKE_DEVSERVER set. Modes:
//
//	serve     prints a URL on a random port, then serves it after a second
//	silent    never prints a URL
//	stubborn  like serve, but its child ignores SIGTERM
//	detached  like serve, but its child moves to a process group of its own
//
// The fake always starts a child process, like just → pnpm → vite.
func TestMain(m *testing.M) {
	if mode := os.Getenv("UNSLOP_FAKE_DEVSERVER"); mode != "" {
		runFakeDevServer(mode)
		return
	}
	code := m.Run()
	if code == 0 && wholePackageRan() {
		if untested := untestedUpdateActions(); len(untested) > 0 {
			fmt.Printf("FAIL: no test checks the update actions %v; add a test whose actionLine returns each\n", untested)
			code = 1
		}
	}
	os.Exit(code)
}

// wholePackageRan reports whether every update test ran: no -run or -skip
// filter, and git installed (the update tests skip without it).
func wholePackageRan() bool {
	if flag.Lookup("test.run").Value.String() != "" || flag.Lookup("test.skip").Value.String() != "" {
		return false
	}
	_, err := exec.LookPath("git")
	return err == nil
}

func runFakeDevServer(mode string) {
	if mode == "child" || mode == "stubborn-child" {
		if mode == "stubborn-child" {
			signal.Ignore(syscall.SIGTERM)
		}
		time.Sleep(time.Hour)
		return
	}
	childMode := "child"
	if mode == "stubborn" {
		childMode = "stubborn-child"
	}
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), "UNSLOP_FAKE_DEVSERVER="+childMode)
	if mode == "detached" {
		child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	if err := child.Start(); err != nil {
		panic(err)
	}
	pids := fmt.Sprintf("%d %d", os.Getpid(), child.Process.Pid)
	if err := os.WriteFile(os.Getenv("UNSLOP_FAKE_PIDS"), []byte(pids), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("fake: starting")
	if mode == "silent" {
		time.Sleep(time.Hour)
		return
	}

	// Pick a free port, print it the way Vite does (colored, after an unrelated
	// URL), and only start answering a second later.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	if err := probe.Close(); err != nil {
		panic(err)
	}
	fmt.Println("  docs: https://example.invalid/docs")
	fmt.Printf("  ➜  Local:   \x1b[36mhttp://localhost:\x1b[1m%d\x1b[22m/\x1b[39m\n", port)
	time.Sleep(time.Second)
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		panic(err)
	}
	panic(http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "fake dev server")
	})))
}

// devRepo is a scratch repo with the harness installed and a Justfile whose
// `dev` recipe runs the fake dev server.
type devRepo struct {
	t      *testing.T
	dir    string
	script string
	mode   string
	pids   string
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func newDevRepo(t *testing.T, mode string) *devRepo {
	t.Helper()
	requireTools(t, "bash", "git", "jq", "just", "ps")
	dir := installInto(t)
	gitIn(t, dir, "init", "-q")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Justfile"), []byte("dev:\n    '"+exe+"'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &devRepo{
		t:      t,
		dir:    dir,
		script: filepath.Join(dir, ".claude/skills/unslop-verify/bin/devserver.sh"),
		mode:   mode,
		pids:   filepath.Join(t.TempDir(), "pids"),
	}
	// A failing test must not leave fake servers behind.
	t.Cleanup(func() {
		for _, pid := range r.fakePIDs() {
			_ = syscall.Kill(pid, syscall.SIGKILL) // most are gone already
		}
	})
	return r
}

func (r *devRepo) run(args ...string) (string, error) {
	r.t.Helper()
	cmd := exec.Command(r.script, args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "UNSLOP_FAKE_DEVSERVER="+r.mode, "UNSLOP_FAKE_PIDS="+r.pids)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *devRepo) mustRun(args ...string) string {
	r.t.Helper()
	out, err := r.run(args...)
	if err != nil {
		r.t.Fatalf("devserver.sh %v: %v\n%s", args, err, out)
	}
	return out
}

// fakePIDs returns the fake server's PID and its child's, once it has started.
func (r *devRepo) fakePIDs() []int {
	b, err := os.ReadFile(r.pids)
	if err != nil {
		return nil // the fake hasn't started
	}
	var pids []int
	for _, field := range strings.Fields(string(b)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			r.t.Fatalf("bad pid file %q", b)
		}
		pids = append(pids, pid)
	}
	return pids
}

func alive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

func get(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

var localURL = regexp.MustCompile(`^http://localhost:(\d+)/$`)

func TestDevServerStartPrintsTheServersURL(t *testing.T) {
	r := newDevRepo(t, "serve")
	url := strings.TrimSpace(r.mustRun("start"))
	if !localURL.MatchString(url) {
		t.Fatalf("start printed %q, want the fake's http://localhost:<random port>/", url)
	}
	if body := get(t, url); body != "fake dev server" {
		t.Errorf("GET %s = %q", url, body)
	}
	if got := strings.TrimSpace(r.mustRun("url")); got != url {
		t.Errorf("url printed %q, want %q", got, url)
	}
	r.mustRun("stop")
	if out, err := r.run("url"); err == nil {
		t.Errorf("url should fail after stop, printed %q", out)
	}
}

func TestDevServerStopStopsChildrenAndFreesPort(t *testing.T) {
	r := newDevRepo(t, "serve")
	url := strings.TrimSpace(r.mustRun("start"))
	pids := r.fakePIDs()
	if len(pids) != 2 {
		t.Fatalf("fake should record itself and its child, got %v", pids)
	}
	out := r.mustRun("stop")
	if !strings.Contains(out, "is free") {
		t.Errorf("stop should confirm the port is free, got: %s", out)
	}
	for _, pid := range pids {
		if alive(pid) {
			t.Errorf("process %d is still running after stop", pid)
		}
	}
	port := localURL.FindStringSubmatch(url)[1]
	if conn, err := net.Dial("tcp", "127.0.0.1:"+port); err == nil {
		conn.Close()
		t.Errorf("port %s still accepts connections after stop", port)
	}
}

func TestDevServerStartTimesOutCleanly(t *testing.T) {
	r := newDevRepo(t, "silent")
	out, err := r.run("start", "--timeout", "2")
	if err == nil {
		t.Fatalf("start should fail when no URL is printed, got: %s", out)
	}
	if !strings.Contains(out, "didn't print") || !strings.Contains(out, "fake: starting") {
		t.Errorf("start should say why and show the end of the log, got: %s", out)
	}
	pids := r.fakePIDs()
	if len(pids) != 2 {
		t.Fatalf("fake should have started with a child, got %v", pids)
	}
	for _, pid := range pids {
		if alive(pid) {
			t.Errorf("process %d is still running after a timed-out start", pid)
		}
	}
	if out, err := r.run("url"); err == nil {
		t.Errorf("url should fail after a timed-out start, printed %q", out)
	}
}

func TestDevServerRefusesSecondStart(t *testing.T) {
	r := newDevRepo(t, "serve")
	url := strings.TrimSpace(r.mustRun("start"))
	out, err := r.run("start")
	if err == nil {
		t.Fatalf("a second start should fail while the first server runs, got: %s", out)
	}
	if !strings.Contains(out, "already running ("+url+")") {
		t.Errorf("should name the running server's URL, got: %s", out)
	}
	if body := get(t, url); body != "fake dev server" {
		t.Errorf("the first server should still answer, got %q", body)
	}
	r.mustRun("stop")
}

func TestDevServerStopKillsWhatIgnoresSIGTERM(t *testing.T) {
	r := newDevRepo(t, "stubborn")
	r.mustRun("start")
	pids := r.fakePIDs()
	if len(pids) != 2 {
		t.Fatalf("fake should record itself and its child, got %v", pids)
	}
	child := pids[1]
	out := r.mustRun("stop")
	if !strings.Contains(out, "so they got SIGKILL") || !strings.Contains(out, strconv.Itoa(child)) {
		t.Errorf("stop should name the child (%d) as needing SIGKILL, got: %s", child, out)
	}
	if !strings.Contains(out, "is free") {
		t.Errorf("stop should confirm the port is free, got: %s", out)
	}
	for _, pid := range pids {
		if alive(pid) {
			t.Errorf("process %d is still running after stop", pid)
		}
	}
}

// A zombie is the one process SIGKILL can't remove: it has already exited and
// stays until its parent reaps it. This test makes one in the server's process
// group, with the test itself as the parent that doesn't reap it yet.
func TestDevServerStopFailsWhenAProcessSurvivesSIGKILL(t *testing.T) {
	r := newDevRepo(t, "serve")
	r.mustRun("start")
	var state struct{ Pgid int }
	if err := json.Unmarshal([]byte(read(t, filepath.Join(r.dir, ".git/unslop-devserver/state.json"))), &state); err != nil {
		t.Fatal(err)
	}
	unreaped := exec.Command(os.Args[0])
	unreaped.Env = append(os.Environ(), "UNSLOP_FAKE_DEVSERVER=child")
	unreaped.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pgid: state.Pgid}
	if err := unreaped.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unreaped.Process.Kill(); _ = unreaped.Wait() }) // already reaped unless the test failed early

	out, err := r.run("stop")
	if err == nil {
		t.Fatalf("stop should fail while a process survives SIGKILL, got: %s", out)
	}
	pid := strconv.Itoa(unreaped.Process.Pid)
	if !strings.Contains(out, "survived SIGKILL") || !strings.Contains(out, pid) {
		t.Errorf("stop should name %s as surviving SIGKILL, got: %s", pid, out)
	}
	for _, pid := range r.fakePIDs() {
		if alive(pid) {
			t.Errorf("fake process %d should have stopped", pid)
		}
	}
	if err := unreaped.Wait(); err == nil {
		t.Error("the unreaped process should have been killed by a signal")
	}
	if out := r.mustRun("stop"); !strings.Contains(out, "is free") {
		t.Errorf("stop once the survivor is gone should succeed, got: %s", out)
	}
}

// Guards against a real case: pnpm runs Vite in a process group of its own,
// so signalling only the process group `start` created left Vite running.
func TestDevServerStopReachesChildInItsOwnProcessGroup(t *testing.T) {
	r := newDevRepo(t, "detached")
	r.mustRun("start")
	pids := r.fakePIDs()
	if len(pids) != 2 {
		t.Fatalf("fake should record itself and its child, got %v", pids)
	}
	serverGroup, err := syscall.Getpgid(pids[0])
	if err != nil {
		t.Fatal(err)
	}
	childGroup, err := syscall.Getpgid(pids[1])
	if err != nil {
		t.Fatal(err)
	}
	if serverGroup == childGroup {
		t.Fatalf("the child should be in its own process group, both are in %d", childGroup)
	}
	out := r.mustRun("stop")
	if strings.Contains(out, "SIGKILL") {
		t.Errorf("SIGTERM should have been enough, got: %s", out)
	}
	for _, pid := range pids {
		if alive(pid) {
			t.Errorf("process %d is still running after stop", pid)
		}
	}
}

func TestDevServerWorksInAWorktree(t *testing.T) {
	main := newDevRepo(t, "serve")
	gitIn(t, main.dir, "add", "-A")
	gitIn(t, main.dir, "commit", "-qm", "harness")
	worktree := filepath.Join(t.TempDir(), "wt")
	gitIn(t, main.dir, "worktree", "add", "-q", worktree)
	r := *main
	r.dir = worktree
	r.script = filepath.Join(worktree, ".claude/skills/unslop-verify/bin/devserver.sh")

	url := strings.TrimSpace(r.mustRun("start"))
	if !localURL.MatchString(url) {
		t.Fatalf("start printed %q", url)
	}
	if got := strings.TrimSpace(r.mustRun("url")); got != url {
		t.Errorf("url printed %q, want %q", got, url)
	}
	if _, err := os.Stat(filepath.Join(main.dir, ".git/worktrees/wt/unslop-devserver/state.json")); err != nil {
		t.Error("the worktree's record should be in its own git dir, .git/worktrees/wt/")
	}
	if out, err := main.run("url"); err == nil {
		t.Errorf("the main checkout has no server of its own, but url printed %q", out)
	}
	if out := r.mustRun("stop"); !strings.Contains(out, "is free") {
		t.Errorf("stop should confirm the port is free, got: %s", out)
	}
}

func TestDevServerFailsOutsideAGitRepo(t *testing.T) {
	r := newDevRepo(t, "serve")
	outside := t.TempDir()
	for _, command := range []string{"start", "url", "stop"} {
		cmd := exec.Command(r.script, command)
		cmd.Dir = outside
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(outside))
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("%s outside a git repo should fail, got: %s", command, out)
		}
		if !strings.Contains(string(out), "is not inside a git repository") {
			t.Errorf("%s should say it needs a git repo, got: %s", command, out)
		}
	}
}

// runHook runs the installed Stop hook in the repo and returns its stderr.
func (r *devRepo) runHook() string {
	r.t.Helper()
	cmd := exec.Command(filepath.Join(r.dir, ".claude/hooks/check-on-stop.sh"))
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "CLAUDE_PROJECT_DIR="+r.dir, "TMPDIR="+r.t.TempDir())
	cmd.Stdin = strings.NewReader(`{"session_id":"unslop-test"}`)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		r.t.Fatalf("hook: %v\n%s", err, stderr.String())
	}
	return stderr.String()
}

func TestHookWarnsWhileDevServerRuns(t *testing.T) {
	r := newDevRepo(t, "serve")
	justfile := filepath.Join(r.dir, "Justfile")
	dev, err := os.ReadFile(justfile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(justfile, append(dev, "check-fast:\n    @true\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	url := strings.TrimSpace(r.mustRun("start"))

	if stderr := r.runHook(); !strings.Contains(stderr, "a dev server is still running at "+url) {
		t.Errorf("hook should warn about the running server, got: %s", stderr)
	}
	r.mustRun("stop")
	if stderr := r.runHook(); strings.Contains(stderr, "dev server") {
		t.Errorf("hook should not warn once the server stopped, got: %s", stderr)
	}
}
