package browse

import (
	"encoding/base64"
	"errors"
	"net/url"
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
		// An unknown field must not be silently ignored.
		"unknown field":       {`{"viewports": ["phone"], "mocks": [], "steps": [{"goto": "/"}]}`, `unknown field "mocks"`},
		"unknown step":        {`{"viewports": ["phone"], "steps": [{"eval": "alert(1)"}]}`, `unknown field "eval"`},
		"two actions":         {`{"viewports": ["phone"], "steps": [{"goto": "/", "screenshot": "x"}]}`, "has 2 actions"},
		"full URL":            {`{"viewports": ["phone"], "steps": [{"goto": "https://example.com/"}]}`, "must be a path"},
		"other host":          {`{"viewports": ["phone"], "steps": [{"goto": "//example.com/"}]}`, "must be a path"},
		"two locators":        {`{"viewports": ["phone"], "steps": [{"click": {"text": "a", "selector": "b"}}]}`, "exactly one of selector, label, text"},
		"no locator":          {`{"viewports": ["phone"], "steps": [{"click": {}}]}`, "exactly one of selector, label, text"},
		"fill without value":  {`{"viewports": ["phone"], "steps": [{"fill": {"label": "Name"}}]}`, "non-empty value"},
		"wait for both":       {`{"viewports": ["phone"], "steps": [{"wait_for": {"path": "/", "text": "x"}}]}`, "exactly one of path, text"},
		"bad path pattern":    {`{"viewports": ["phone"], "steps": [{"wait_for": {"path": "/[x"}}]}`, "syntax error in pattern"},
		"relative path":       {`{"viewports": ["phone"], "steps": [{"wait_for": {"path": "trips"}}]}`, "must start with /"},
		"bad shot name":       {`{"viewports": ["phone"], "steps": [{"screenshot": "../x"}]}`, "letters, digits"},
		"final shot name":     {`{"viewports": ["phone"], "steps": [{"screenshot": "final"}]}`, "already used"},
		"two objects":         {`{"viewports": ["phone"], "steps": [{"goto": "/"}]} {}`, "more than one JSON value"},
		"too many clicks":     {`{"viewports": ["phone"], "steps": [{"click": {"text": "Go", "clicks": 5}}]}`, "outside 1-3"},
		"intercept no action": {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"path": "/api"}]}`, "intercept 1: give delay_ms, status, or both"},
		"intercept body only": {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"path": "/api", "body": "x"}]}`, "give delay_ms"},
		"body without status": {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"path": "/api", "delay_ms": 10, "body": "x"}]}`, "body needs a status"},
		"bad status":          {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"path": "/api", "status": 99}]}`, "outside 200-599"},
		"huge delay":          {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"path": "/api", "delay_ms": 600000}]}`, "outside 1-60000"},
		"intercept full URL":  {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"path": "http://x/api", "status": 500}]}`, "must start with /"},
		"lowercase method":    {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"method": "post", "path": "/api", "status": 500}]}`, `method "post"`},
		"intercept typo":      {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "intercept": [{"path": "/api", "delay": 10}]}`, `unknown field "delay"`},
		"expect no count":     {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "expect_requests": [{"path": "/api"}]}`, "expect_requests 1: needs a count"},
		"expect bad path":     {`{"viewports": ["phone"], "steps": [{"goto": "/"}], "expect_requests": [{"path": "/[x", "count": 1}]}`, "syntax error in pattern"},
		"https goto":          {`{"viewports": ["phone"], "steps": [{"goto": "https://localhost:3000/"}]}`, "must be a path"},
		"two expectations":    {`{"viewports": ["phone"], "steps": [{"expect": {"text": "Go", "absent": true, "width": 10}}]}`, "expect checks one thing"},
		"expect no locator":   {`{"viewports": ["phone"], "steps": [{"expect": {"absent": true}}]}`, "exactly one of selector, label, text"},
		"attribute no value":  {`{"viewports": ["phone"], "steps": [{"expect": {"label": "Name", "attribute": {"name": "aria-invalid"}}}]}`, "needs a name and a value"},
		"empty contains":      {`{"viewports": ["phone"], "steps": [{"expect": {"selector": "h1", "contains": ""}}]}`, "non-empty text"},
		"zero width":          {`{"viewports": ["phone"], "steps": [{"expect": {"text": "Go", "width": 0}}]}`, "more than 0 pixels"},
		"read without into":   {`{"viewports": ["phone"], "steps": [{"read": {"label": "Join link"}}]}`, "read needs into"},
		"bad variable name":   {`{"viewports": ["phone"], "steps": [{"read": {"label": "Join link", "into": "1link"}}]}`, "read needs into"},
		"unread variable":     {`{"viewports": ["phone"], "steps": [{"goto": "{{link}}"}]}`, "{{link}} isn't set by an earlier read step"},
		"variable read later": {`{"viewports": ["phone"], "steps": [{"fill": {"label": "Name", "value": "{{who}}"}}, {"read": {"selector": "h1", "into": "who"}}]}`, "step 1: {{who}} isn't set"},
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

func TestParseScenarioAcceptsExpectAndRead(t *testing.T) {
	sc, err := ParseScenario([]byte(`{
		"viewports": ["phone"],
		"steps": [
			{"goto": "/trips/new"},
			{"read": {"label": "Join link", "into": "join_link"}},
			{"read": {"selector": "a.invite", "attribute": "href", "into": "invite"}},
			{"goto": "{{join_link}}"},
			{"goto": "http://localhost:3000/trips"},
			{"fill": {"label": "Name", "value": "Ben from {{invite}}"}},
			{"expect": {"selector": "form"}},
			{"expect": {"selector": "form", "absent": true}},
			{"expect": {"label": "Name", "attribute": {"name": "aria-invalid", "value": "true"}}},
			{"expect": {"selector": "ul", "contains": "Ben (admin)"}},
			{"expect": {"text": "Copy link", "width": 96, "height": 32.5}},
			{"wait_for": {"text": "{{invite}}"}}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range sc.Steps[1:] {
		names = append(names, s.String())
	}
	want := `read label="Join link" into join_link|read selector="a.invite" href into invite|goto {{join_link}}|goto http://localhost:3000/trips|fill label="Name"|` +
		`expect selector="form"|expect selector="form" absent|expect label="Name" aria-invalid="true"|expect selector="ul" contains "Ben (admin)"|` +
		`expect text="Copy link" width 96 height 32.5|wait_for text="{{invite}}"`
	if got := strings.Join(names, "|"); got != want {
		t.Errorf("steps:\n got  %s\n want %s", got, want)
	}
	vars := map[string]string{"join_link": "http://localhost:3000/join/abc", "invite": "{{join_link}}"}
	if got := *sc.Steps[3].substitute(vars).Goto; got != "http://localhost:3000/join/abc" {
		t.Errorf("goto after substitution = %s", got)
	}
	// A variable's text is substituted once, never read again as a template.
	if got := *sc.Steps[5].substitute(vars).Fill.Value; got != "Ben from {{join_link}}" {
		t.Errorf("fill value after substitution = %s", got)
	}
	if *sc.Steps[5].Fill.Value != "Ben from {{invite}}" {
		t.Errorf("substitute changed the parsed step: %s", *sc.Steps[5].Fill.Value)
	}
}

func TestGotoURLStaysOnTheDevServer(t *testing.T) {
	const origin = "http://localhost:3000"
	for target, want := range map[string]string{
		"/trips/new":                       origin + "/trips/new",
		"http://localhost:3000/join/abc?x": "http://localhost:3000/join/abc?x",
	} {
		if got, err := gotoURL(origin, target); err != nil || got != want {
			t.Errorf("gotoURL(%q) = %q, %v; want %q", target, got, err, want)
		}
	}
	for _, target := range []string{
		"http://example.com/join/abc", "http://localhost:4000/join", "https://localhost:3000/join",
		"http://user@localhost:3000/join", "//example.com/x", "javascript:alert(1)", "join/abc", "",
	} {
		if _, err := gotoURL(origin, target); err == nil || !strings.Contains(err.Error(), "isn't on the dev server's origin http://localhost:3000") {
			t.Errorf("gotoURL(%q) = %v, want a refusal", target, err)
		}
	}
}

func TestParseScenarioAcceptsInterceptsAndExpectations(t *testing.T) {
	sc, err := ParseScenario([]byte(`{
		"viewports": ["phone"],
		"steps": [{"goto": "/trip"}, {"click": {"text": "Create trip", "clicks": 2}}],
		"intercept": [
			{"method": "POST", "path": "/_serverFn/*", "contains": "createTrip", "delay_ms": 1500},
			{"path": "/api/trips", "status": 500, "body": "{\"error\": \"down\"}"}
		],
		"expect_requests": [{"method": "POST", "path": "/_serverFn/*", "contains": "createTrip", "count": 1}]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := sc.Steps[1].String(); got != `click text="Create trip" x2` {
		t.Errorf("click step = %s", got)
	}
	if got := sc.Intercept[0].String(); got != `POST /_serverFn/* contains "createTrip"` {
		t.Errorf("intercept = %s", got)
	}
	if in := sc.Intercept[1]; in.Status != 500 || *in.Body != `{"error": "down"}` || in.Method != "" {
		t.Errorf("intercept 2 = %+v", in)
	}
	if ex := sc.ExpectRequests[0]; *ex.Count != 1 || ex.Contains != "createTrip" {
		t.Errorf("expect_requests = %+v", ex)
	}
}

// The server function URL is the one a TanStack Start dev server (1.170)
// gave a createServerFn named createTrip: its id is base64url JSON naming the
// export, which agents decoded by hand before contains could find it.
func TestRequestMatchFindsAFunctionNameInAnEncodedURL(t *testing.T) {
	const serverFn = "http://localhost:3000/_serverFn/eyJmaWxlIjoiL3NyYy9yb3V0ZXMvdHJpcC50c3g_dHNzLXNlcnZlcmZuLXNwbGl0IiwiZXhwb3J0IjoiY3JlYXRlVHJpcF9jcmVhdGVTZXJ2ZXJGbl9oYW5kbGVyIn0"
	cases := []struct {
		match  RequestMatch
		method string
		url    string
		want   bool
	}{
		{RequestMatch{Method: "POST", Path: "/_serverFn/*", Contains: "createTrip"}, "POST", serverFn, true},
		{RequestMatch{Path: "/_serverFn/*", Contains: "createTrip_createServerFn_handler"}, "POST", serverFn, true},
		{RequestMatch{Path: "/_serverFn/*", Contains: "deleteTrip"}, "POST", serverFn, false},
		{RequestMatch{Method: "GET", Path: "/_serverFn/*", Contains: "createTrip"}, "POST", serverFn, false},
		{RequestMatch{Path: "/_serverFn", Contains: "createTrip"}, "POST", serverFn, false},
		// A GET server function carries its id in the query instead.
		{RequestMatch{Path: "/rpc", Contains: "listTrips"}, "GET", "http://localhost:3000/rpc?fn=" + base64.StdEncoding.EncodeToString([]byte(`{"name":"listTrips"}`)), true},
		{RequestMatch{Path: "/api/trips", Contains: "city=Lisbon"}, "GET", "http://localhost:3000/api/trips?city=Lisbon&x=1", true},
		{RequestMatch{Path: "/api/trips", Contains: "São Paulo"}, "GET", "http://localhost:3000/api/trips?city=S%C3%A3o+Paulo", true},
		{RequestMatch{Path: "/api/*/members"}, "GET", "http://localhost:3000/api/7/members", true},
		{RequestMatch{Path: "/api/*"}, "GET", "http://localhost:3000/api/7/members", false},
	}
	for _, c := range cases {
		u, err := url.Parse(c.url)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.match.matches(c.method, u); got != c.want {
			plain, decoded := requestText(u)
			t.Errorf("%s matches %s %s = %v, want %v (text %q, decoded %q)", c.match, c.method, c.url, got, c.want, plain, decoded)
		}
	}
}

func TestRequestTextDecodesOnlyBase64Text(t *testing.T) {
	u, err := url.Parse("http://localhost:3000/trips/lisbon/members?page=2")
	if err != nil {
		t.Fatal(err)
	}
	if plain, decoded := requestText(u); plain != "/trips/lisbon/members?page=2" || decoded != "" {
		t.Errorf("requestText = %q, %q; ordinary words aren't base64 text", plain, decoded)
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
