package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests run the installed browser.sh with a fake unslop on PATH. The
// real `unslop browse` is tested in internal/browse.

func runBrowserSh(t *testing.T, unslopBody string, args ...string) (out string, code int, dir string) {
	t.Helper()
	requireTools(t, "bash")
	dir = installInto(t)
	path := "/usr/bin:/bin"
	if unslopBody != "" {
		path = filepath.Dir(fakeScript(t, "unslop", unslopBody)) + ":" + path
	}
	cmd := exec.Command(filepath.Join(dir, ".claude/skills/unslop-verify/bin/browser.sh"), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+path)
	b, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(b), code, dir
}

func TestBrowserShFailsClearlyWithoutUnslop(t *testing.T) {
	out, code, _ := runBrowserSh(t, "", "run", "--url", "http://localhost:5173", "s.json")
	if code != 3 || !strings.Contains(out, "unslop isn't on PATH") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

// An unslop from before show and rerun has browse but not browse show.
func TestBrowserShFailsClearlyWithAnUnslopThatHasNoBrowseShow(t *testing.T) {
	out, code, _ := runBrowserSh(t, `[ "$1" = version ] && echo "unslop 0.2.0" && exit 0
[ "$1 $2" = "browse --help" ] && exit 0
exit 1
`, "show", "20261219-213356-a1b2c3")
	if code != 3 || !strings.Contains(out, "unslop 0.2.0 has no 'browse show' command") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

// browser.sh is allow-listed, and an allow rule matches by prefix, so it must
// hand every argument to unslop as data and never run one as a command.
func TestBrowserShPassesArgumentsAsDataAndKeepsTheExitCode(t *testing.T) {
	log := filepath.Join(t.TempDir(), "args")
	out, code, dir := runBrowserSh(t, `[ "$1 $2 $3" = "browse show --help" ] && exit 0
printf '%s\n' "$@" > "`+log+`"
exit 1
`, "run", "--url", "http://localhost:5173", "$(touch pwned)", "; touch pwned2")
	if code != 1 {
		t.Errorf("exit %d, want unslop's exit code 1:\n%s", code, out)
	}
	want := "browse\nrun\n--url\nhttp://localhost:5173\n$(touch pwned)\n; touch pwned2\n"
	if got := read(t, log); got != want {
		t.Errorf("unslop got arguments:\n%s\nwant:\n%s", got, want)
	}
	for _, f := range []string{"pwned", "pwned2"} {
		if exists(filepath.Join(dir, f)) {
			t.Errorf("an argument ran as a command: %s exists", f)
		}
	}
}

func TestBrowserShUsage(t *testing.T) {
	out, code, _ := runBrowserSh(t, "", "--help")
	if code != 0 || !strings.Contains(out, "browser.sh run --url URL SCENARIO.json") || !strings.Contains(out, "browser.sh show RUN-ID") || !strings.Contains(out, "browser.sh rerun --url URL RUN-ID") {
		t.Errorf("--help: exit %d, output:\n%s", code, out)
	}
	if _, code, _ := runBrowserSh(t, ""); code != 2 {
		t.Errorf("no arguments: exit %d, want 2", code)
	}
}
