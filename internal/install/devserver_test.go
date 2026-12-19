package install

import (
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
//
// The fake always starts a child process, like just → pnpm → vite.
func TestMain(m *testing.M) {
	if mode := os.Getenv("UNSLOP_FAKE_DEVSERVER"); mode != "" {
		runFakeDevServer(mode)
		return
	}
	os.Exit(m.Run())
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

func newDevRepo(t *testing.T, mode string) *devRepo {
	t.Helper()
	requireTools(t, "bash", "git", "jq", "just", "ps")
	dir := installInto(t)
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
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

func TestDevServerStopFailsWhenAProcessSurvives(t *testing.T) {
	r := newDevRepo(t, "stubborn")
	r.mustRun("start")
	pids := r.fakePIDs()
	if len(pids) != 2 {
		t.Fatalf("fake should record itself and its child, got %v", pids)
	}
	server, child := pids[0], pids[1]
	out, err := r.run("stop")
	if err == nil {
		t.Fatalf("stop should fail while a process ignores SIGTERM, got: %s", out)
	}
	if !strings.Contains(out, strconv.Itoa(child)) {
		t.Errorf("stop should name the surviving PID %d, got: %s", child, out)
	}
	if alive(server) {
		t.Errorf("the server (%d) should have stopped", server)
	}
	if !alive(child) {
		t.Fatalf("the stubborn child (%d) should still be running", child)
	}
	if err := syscall.Kill(child, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && alive(child); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if out := r.mustRun("stop"); !strings.Contains(out, "is free") {
		t.Errorf("stop after the survivor is gone should succeed, got: %s", out)
	}
}
