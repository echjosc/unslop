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
	return runBrowserShWithMise(t, "", unslopBody, args...)
}

// runBrowserShWithMise also puts a fake mise on PATH, unless miseBody is empty.
func runBrowserShWithMise(t *testing.T, miseBody, unslopBody string, args ...string) (out string, code int, dir string) {
	t.Helper()
	requireTools(t, "bash")
	dir = installInto(t)
	path := "/usr/bin:/bin"
	if unslopBody != "" {
		path = filepath.Dir(fakeScript(t, "unslop", unslopBody)) + ":" + path
	}
	if miseBody != "" {
		path = filepath.Dir(fakeScript(t, "mise", miseBody)) + ":" + path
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

// browser.sh used to run whichever unslop came first on PATH, and on tripmates
// that was an old one instead of the version mise.toml pins.
func TestBrowserShRunsTheUnslopMiseTOMLPins(t *testing.T) {
	log := filepath.Join(t.TempDir(), "args")
	pinned := fakeScript(t, "unslop", `[ "$1 $2 $3" = "browse show --help" ] && exit 0
printf 'pinned %s\n' "$@" > "`+log+`"
exit 1
`)
	out, code, _ := runBrowserShWithMise(t,
		`[ "$1 $2" = "which unslop" ] && echo "`+pinned+`" && exit 0
exit 1
`,
		`printf 'from PATH\n' > "`+log+`"; exit 0`,
		"show", "20261219-213356-a1b2c3")
	if code != 1 || strings.Contains(out, "from PATH") {
		t.Errorf("exit %d, want the pinned unslop's exit code 1 and no PATH fallback:\n%s", code, out)
	}
	if got := read(t, log); got != "pinned browse\npinned show\npinned 20261219-213356-a1b2c3\n" {
		t.Errorf("the pinned unslop wasn't the one that ran; log:\n%s", got)
	}
}

func TestBrowserShFallsBackToPATHWhenMiseHasNoUnslop(t *testing.T) {
	out, code, _ := runBrowserShWithMise(t,
		`echo "mise ERROR unslop is a mise bin however it is not currently active." >&2; exit 1`,
		`[ "$1" = version ] && echo "unslop 0.4.0" && exit 0
exit 0
`,
		"show", "20261219-213356-a1b2c3")
	if code != 0 || !strings.Contains(out, "mise has no unslop for this repo (mise ERROR unslop is a mise bin however it is not currently active.), so using ") || !strings.Contains(out, "(unslop 0.4.0), which may not be the version mise.toml pins") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}

// UNSLOP_BIN points browser.sh at a dev build of unslop, ahead of mise and PATH.
func TestBrowserShRunsUnslopBin(t *testing.T) {
	log := filepath.Join(t.TempDir(), "args")
	devBuild := fakeScript(t, "unslop-dev", `[ "$1 $2 $3" = "browse show --help" ] && exit 0
printf 'dev %s\n' "$@" > "`+log+`"
exit 1
`)
	t.Setenv("UNSLOP_BIN", devBuild)
	out, code, _ := runBrowserShWithMise(t,
		`printf 'mise ran\n' > "`+log+`"; exit 1`,
		`printf 'from PATH\n' > "`+log+`"; exit 0`,
		"show", "20261219-213356-a1b2c3")
	if code != 1 {
		t.Errorf("exit %d, want the dev build's exit code 1:\n%s", code, out)
	}
	if got := read(t, log); got != "dev browse\ndev show\ndev 20261219-213356-a1b2c3\n" {
		t.Errorf("UNSLOP_BIN wasn't the unslop that ran; log:\n%s", got)
	}
}

func TestBrowserShFailsClearlyWhenUnslopBinIsNotExecutable(t *testing.T) {
	t.Setenv("UNSLOP_BIN", filepath.Join(t.TempDir(), "missing"))
	out, code, _ := runBrowserSh(t, `exit 0`, "show", "20261219-213356-a1b2c3")
	if code != 3 || !strings.Contains(out, "UNSLOP_BIN is set to") || !strings.Contains(out, "isn't an executable file") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
}
