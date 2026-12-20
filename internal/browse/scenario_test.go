package browse

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseScenarioAcceptsEveryStep(t *testing.T) {
	sc, err := ParseScenario([]byte(`{
		"viewports": ["phone", 1280],
		"steps": [
			{"goto": "/trips/new?draft=1"},
			{"fill": {"label": "Trip name", "value": "Lisbon"}},
			{"click": {"text": "Create trip", "timeout_ms": 2000}},
			{"wait_for": {"path": "/trips/*"}},
			{"wait_for": {"text": "Lisbon"}},
			{"screenshot": "created"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	phone, desktop := sc.Viewports[0], sc.Viewports[1]
	if phone != (Viewport{Name: "phone", Width: 375, Height: 812, Scale: 3, Mobile: true}) {
		t.Errorf("phone = %+v", phone)
	}
	if desktop.Name != "1280" || desktop.Width != 1280 || desktop.Mobile {
		t.Errorf("1280 = %+v", desktop)
	}
	var names []string
	for _, s := range sc.Steps {
		names = append(names, s.String())
	}
	want := `goto /trips/new?draft=1|fill label="Trip name"|click text="Create trip"|wait_for path=/trips/*|wait_for text="Lisbon"|screenshot created`
	if got := strings.Join(names, "|"); got != want {
		t.Errorf("steps:\n got  %s\n want %s", got, want)
	}
}

func TestParseScenarioRejects(t *testing.T) {
	cases := map[string]struct{ json, want string }{
		"no viewports":       {`{"steps": [{"goto": "/"}]}`, "no viewports"},
		"unknown viewport":   {`{"viewports": ["tablet"], "steps": [{"goto": "/"}]}`, `not "phone" or a width`},
		"tiny width":         {`{"viewports": [50], "steps": [{"goto": "/"}]}`, "outside 200-3840"},
		"duplicate viewport": {`{"viewports": [1280, 1280], "steps": [{"goto": "/"}]}`, "listed twice"},
		"no steps":           {`{"viewports": ["phone"]}`, "no steps"},
		// Phase 1 has no intercept; an unknown field must not be silently ignored.
		"unknown field":      {`{"viewports": ["phone"], "intercept": [], "steps": [{"goto": "/"}]}`, `unknown field "intercept"`},
		"unknown step":       {`{"viewports": ["phone"], "steps": [{"eval": "alert(1)"}]}`, `unknown field "eval"`},
		"two actions":        {`{"viewports": ["phone"], "steps": [{"goto": "/", "screenshot": "x"}]}`, "has 2 actions"},
		"full URL":           {`{"viewports": ["phone"], "steps": [{"goto": "https://example.com/"}]}`, "must be a path"},
		"other host":         {`{"viewports": ["phone"], "steps": [{"goto": "//example.com/"}]}`, "must be a path"},
		"two locators":       {`{"viewports": ["phone"], "steps": [{"click": {"text": "a", "selector": "b"}}]}`, "exactly one of selector, label, text"},
		"no locator":         {`{"viewports": ["phone"], "steps": [{"click": {}}]}`, "exactly one of selector, label, text"},
		"fill without value": {`{"viewports": ["phone"], "steps": [{"fill": {"label": "Name"}}]}`, "non-empty value"},
		"wait for both":      {`{"viewports": ["phone"], "steps": [{"wait_for": {"path": "/", "text": "x"}}]}`, "exactly one of path, text"},
		"bad path pattern":   {`{"viewports": ["phone"], "steps": [{"wait_for": {"path": "/[x"}}]}`, "syntax error in pattern"},
		"relative path":      {`{"viewports": ["phone"], "steps": [{"wait_for": {"path": "trips"}}]}`, "must start with /"},
		"bad shot name":      {`{"viewports": ["phone"], "steps": [{"screenshot": "../x"}]}`, "letters, digits"},
		"final shot name":    {`{"viewports": ["phone"], "steps": [{"screenshot": "final"}]}`, "already used"},
		"two objects":        {`{"viewports": ["phone"], "steps": [{"goto": "/"}]} {}`, "more than one JSON value"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseScenario([]byte(c.json))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestCheckServerURL(t *testing.T) {
	ok := map[string]string{
		"http://localhost:5173":      "http://localhost:5173",
		"http://localhost:5173/app/": "http://localhost:5173",
		"http://127.0.0.1:8787":      "http://127.0.0.1:8787",
		"http://[::1]:3000/":         "http://[::1]:3000",
	}
	for in, want := range ok {
		if got, err := CheckServerURL(in); err != nil || got != want {
			t.Errorf("CheckServerURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "https://localhost:5173", "http://example.com", "http://10.0.0.1:3000", "file:///etc/passwd", "http://user:pw@localhost:1", "localhost:5173"} {
		if _, err := CheckServerURL(in); err == nil {
			t.Errorf("CheckServerURL(%q) accepted a URL that isn't the local dev server", in)
		}
	}
}

func TestFindChromeFailsClearlyForAMissingPath(t *testing.T) {
	_, err := FindChrome(filepath.Join(t.TempDir(), "chrome"))
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != ExitMissing || !strings.Contains(err.Error(), "UNSLOP_CHROME") {
		t.Errorf("err = %v, want exit %d naming UNSLOP_CHROME", err, ExitMissing)
	}
}

func TestEvidenceRootIsSharedByWorktrees(t *testing.T) {
	repo := gitRepo(t)
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	worktree := filepath.Join(t.TempDir(), "wt")
	git(t, repo, "worktree", "add", "-q", worktree)

	fromRepo, err := EvidenceRoot(repo)
	if err != nil {
		t.Fatal(err)
	}
	fromWorktree, err := EvidenceRoot(worktree)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(repo, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(resolved, "unslop-evidence"); fromRepo != want || fromWorktree != want {
		t.Errorf("evidence root: repo %s, worktree %s, want both %s", fromRepo, fromWorktree, want)
	}
}

func TestEvidenceRootFailsOutsideAGitRepo(t *testing.T) {
	_, err := EvidenceRoot(t.TempDir())
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != ExitMissing {
		t.Errorf("err = %v, want exit %d", err, ExitMissing)
	}
}

// gitRepo makes an empty repo; its path has symlinks resolved, as git reports it.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q")
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
