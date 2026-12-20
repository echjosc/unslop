package browse

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// These tests run real headless Chrome against fixtureApp. They skip with
// -short, and without Chrome except in CI (see requireChrome).

const head = `<!doctype html><html><head><meta name="viewport" content="width=device-width, initial-scale=1"><title>fixture</title></head><body>`

// fixtureApp is a tiny site: a form that creates a trip, a page with no
// viewport meta tag, a page with an element wider than a phone, and one whose
// wide element is inside a sideways-scrolling container.
func fixtureApp() http.Handler {
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, body)
		}
	}
	mux.HandleFunc("GET /{$}", page(head+`<p>home</p></body></html>`))
	mux.HandleFunc("GET /new", page(head+`
		<form method="post" action="/trips">
			<label for="name">Trip name</label> <input id="name" name="name" value="draft">
			<button type="submit">Create trip</button>
		</form>
		<script>
			console.error("fixture console error");
			setTimeout(() => { throw new Error("fixture exception"); }, 0);
		</script></body></html>`))
	mux.HandleFunc("POST /trips", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/trips/"+strings.ToLower(r.FormValue("name")), http.StatusSeeOther)
	})
	mux.HandleFunc("GET /trips/{name}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, head+`<h1>Trip: %s</h1></body></html>`, r.PathValue("name"))
	})
	mux.HandleFunc("GET /no-meta", page(`<!doctype html><html><head><title>x</title></head><body><p>no meta</p></body></html>`))
	mux.HandleFunc("GET /wide", page(head+`<div id="wide" class="banner" style="width:500px">wide</div></body></html>`))
	mux.HandleFunc("GET /scroller", page(head+`<div style="overflow-x:auto"><div id="inner" style="width:900px">table</div></div></body></html>`))
	// /guarded disables its button while the request is out; /unguarded
	// doesn't, so a double click there creates two trips.
	for _, name := range []string{"guarded", "unguarded"} {
		mux.HandleFunc("GET /"+name, page(head+`
		<form id="f"><button type="submit">Create trip</button></form>
		<p id="status"></p>
		<script>
			const guarded = location.pathname === "/guarded";
			const button = document.querySelector("button");
			document.getElementById("f").addEventListener("submit", async (event) => {
				event.preventDefault();
				if (guarded) button.disabled = true;
				const res = await fetch("/api/trips", {method: "POST", body: "{}"});
				document.getElementById("status").textContent = res.ok ? "Created" : "Couldn't create the trip: " + await res.text();
				if (guarded) button.disabled = false;
			});
		</script></body></html>`))
	}
	mux.HandleFunc("POST /api/trips", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"ok": true}`)
	})
	// /late asks for something that answers 404 only after the steps are done.
	mux.HandleFunc("GET /late", page(head+`<p>late</p><script>fetch("/late-missing");</script></body></html>`))
	mux.HandleFunc("GET /late-missing", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(time.Second)
		http.NotFound(w, nil)
	})
	// /hydrating is server-rendered HTML whose script arrives late, like a
	// code-split chunk an SSR framework imports after the load event. Until it
	// runs, the button submits the form natively (a GET to /hydrating?name=...);
	// when it runs, it resets the field, as a framework rendering its own
	// state over the server's HTML does.
	mux.HandleFunc("GET /hydrating", page(head+`
		<form id="f"><label for="name">Trip name</label> <input id="name" name="name"> <button type="submit">Create trip</button></form>
		<p id="status"></p>
		<script>
			addEventListener("load", () => {
				const script = document.createElement("script");
				script.src = "/hydrate.js";
				document.head.append(script);
			});
		</script></body></html>`))
	// /controlled renders its fields from state, as React or Solid do: the
	// page reads only state, and it writes state back into the fields every
	// 50ms, so a value set without the input or change event a user's edit
	// fires is lost. The date takes "input", the select only "change", and
	// Guests accepts only digits.
	mux.HandleFunc("GET /controlled", page(head+`
		<form id="f">
			<label for="start">Start date</label> <input id="start" type="date">
			<label for="time">Meet at</label> <input id="time" type="time">
			<label for="currency">Currency</label>
			<select id="currency"><option value="">Pick one</option><option value="eur">Euro</option><option value="usd">US dollar</option></select>
			<label for="guests">Guests</label> <input id="guests">
			<button type="submit">Create trip</button>
		</form>
		<p id="status"></p>
		<script>
			const state = {start: "", time: "", currency: "", guests: ""};
			const field = (id) => document.getElementById(id);
			const render = () => { for (const id in state) field(id).value = state[id]; };
			for (const id of ["start", "time", "guests"]) {
				field(id).addEventListener("input", (event) => {
					if (id !== "guests" || /^\d*$/.test(event.target.value)) state[id] = event.target.value;
					render();
				});
			}
			field("currency").addEventListener("change", (event) => { state.currency = event.target.value; render(); });
			setInterval(render, 50);
			field("f").addEventListener("submit", (event) => {
				event.preventDefault();
				field("status").textContent = "Created " + state.start + " " + state.time + " " + state.currency + " " + state.guests;
			});
		</script></body></html>`))
	// /invite is a trip's invite page: its script fills in the join link
	// after load, and Join marks the empty name field invalid 200ms later.
	mux.HandleFunc("GET /invite", page(head+`
		<p id="members" data-trip="lisbon">Ann (admin)</p>
		<label for="link">Join link</label> <input id="link" readonly>
		<label for="other">Other link</label> <input id="other" readonly value="http://example.com/trips/lisbon">
		<form id="join">
			<label for="name">Your name</label> <input id="name" aria-invalid="false">
			<button type="button" id="join-button">Join</button>
			<button type="button" id="copy" style="width:120px; height:40px">Copy link</button>
		</form>
		<div id="gone" style="display:none">hidden</div>
		<script>
			addEventListener("load", () => setTimeout(() => {
				document.getElementById("link").value = location.origin + "/trips/" + document.getElementById("members").dataset.trip;
			}, 200));
			document.getElementById("join-button").addEventListener("click", () => setTimeout(() => {
				const name = document.getElementById("name");
				name.setAttribute("aria-invalid", name.value === "" ? "true" : "false");
			}, 200));
		</script></body></html>`))
	mux.HandleFunc("GET /hydrate.js", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(time.Second)
		w.Header().Set("Content-Type", "text/javascript")
		fmt.Fprint(w, `
			const input = document.getElementById("name");
			input.value = "";
			document.getElementById("f").addEventListener("submit", async (event) => {
				event.preventDefault();
				await fetch("/api/trips", {method: "POST", body: input.value});
				document.getElementById("status").textContent = "Created " + input.value;
			});`)
	})
	return mux
}

// requireChrome returns the Chrome to test with. Without one, a test skips,
// except in CI, where it fails: a green CI run must mean the browser tests ran.
func requireChrome(t testing.TB) string {
	t.Helper()
	chrome, err := FindChrome(os.Getenv("UNSLOP_CHROME"))
	if err == nil {
		return chrome
	}
	if os.Getenv("CI") != "" {
		t.Fatalf("CI is set, so the browser tests must run, but: %v", err)
	}
	t.Skipf("no Chrome: %v", err)
	return ""
}

type run struct {
	dir string
	out string
	err error
	rec Record
}

func runScenario(t *testing.T, scenario string) run {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	chrome := requireChrome(t)
	server := httptest.NewServer(fixtureApp())
	t.Cleanup(server.Close)
	repo := gitRepo(t)
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	path := filepath.Join(t.TempDir(), "scenario.json")
	writeFile(t, path, scenario)

	var out bytes.Buffer
	dir, err := Run(context.Background(), Options{Dir: repo, URL: server.URL, Scenario: path, Chrome: chrome, Version: "test", Out: &out})
	r := run{dir: dir, out: out.String(), err: err}
	if dir == "" {
		t.Fatalf("no evidence written: %v\n%s", err, r.out)
	}
	if want := filepath.Join(repo, ".git", "unslop-evidence"); filepath.Dir(dir) != want {
		t.Errorf("evidence in %s, want a folder in %s", dir, want)
	}
	data, readErr := os.ReadFile(filepath.Join(dir, "run.json"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err := json.Unmarshal(data, &r.rec); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r run) viewport(t *testing.T, name string) ViewportResult {
	t.Helper()
	for _, vp := range r.rec.Viewports {
		if vp.Name == name {
			return vp
		}
	}
	t.Fatalf("no viewport %s in run.json", name)
	return ViewportResult{}
}

func (r run) check(t *testing.T, viewport, check, path string) CheckResult {
	t.Helper()
	for _, c := range r.viewport(t, viewport).Checks {
		if c.Check == check && c.Path == path {
			return c
		}
	}
	t.Fatalf("no %s check on %s at %s in run.json:\n%s", check, path, viewport, r.out)
	return CheckResult{}
}

func exitCode(err error) int {
	var exit *ExitError
	if errors.As(err, &exit) {
		return exit.Code
	}
	if err != nil {
		return -1
	}
	return 0
}

func TestRunSubmitsAFormAtPhoneAndDesktopWidths(t *testing.T) {
	scenario := `{
		"viewports": ["phone", 1280],
		"steps": [
			{"goto": "/new"},
			{"fill": {"label": "Trip name", "value": "Lisbon"}},
			{"click": {"text": "Create trip"}},
			{"wait_for": {"path": "/trips/*"}},
			{"wait_for": {"text": "Trip: lisbon"}},
			{"screenshot": "created"}
		]
	}`
	r := runScenario(t, scenario)
	if r.err != nil || !r.rec.Passed {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
	var stored, written bytes.Buffer
	if err := json.Compact(&stored, r.rec.Scenario); err != nil {
		t.Fatal(err)
	}
	if err := json.Compact(&written, []byte(scenario)); err != nil {
		t.Fatal(err)
	}
	if stored.String() != written.String() {
		t.Errorf("run.json should keep the scenario as written, got %s", r.rec.Scenario)
	}
	for _, name := range []string{"phone", "1280"} {
		vp := r.viewport(t, name)
		if !strings.HasSuffix(vp.FinalURL, "/trips/lisbon") {
			t.Errorf("%s: final URL %s, want /trips/lisbon (fill replaces the field's value)", name, vp.FinalURL)
		}
		for _, file := range []string{"page.txt", "final.png", "created.png"} {
			data, err := os.ReadFile(filepath.Join(r.dir, name, file))
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			if vp.Files[file] != hex.EncodeToString(sum[:]) {
				t.Errorf("%s/%s: run.json hash doesn't match the file", name, file)
			}
			if !strings.Contains(r.out, name+"/"+file+" sha256:"+vp.Files[file]) {
				t.Errorf("output doesn't list %s/%s with its hash:\n%s", name, file, r.out)
			}
		}
		if text, _ := os.ReadFile(filepath.Join(r.dir, name, "page.txt")); !strings.Contains(string(text), "Trip: lisbon") {
			t.Errorf("%s/page.txt = %q", name, text)
		}
		var console []string
		for _, c := range vp.Console {
			console = append(console, c.Type+": "+c.Text)
		}
		joined := strings.Join(console, "\n")
		if !strings.Contains(joined, "error: fixture console error") || !strings.Contains(joined, "exception: ") || !strings.Contains(joined, "fixture exception") {
			t.Errorf("%s: console errors and exceptions not recorded, got:\n%s", name, joined)
		}
	}
	if c := r.check(t, "phone", "viewport-meta", "/trips/lisbon"); !c.OK {
		t.Errorf("viewport-meta failed on a page that has it: %+v", c)
	}
	if c := r.check(t, "phone", "no-sideways-scroll", "/new"); !c.OK {
		t.Errorf("no-sideways-scroll failed on a narrow page: %+v", c)
	}
	if n := len(r.viewport(t, "1280").Checks); n != 0 {
		t.Errorf("the phone checks ran at 1280: %+v", r.viewport(t, "1280").Checks)
	}
	if len(r.rec.Git.Head) != 40 || r.rec.Git.Dirty || !strings.Contains(r.rec.Chrome, "Chrome") {
		t.Errorf("git state or Chrome version not recorded: %+v %q", r.rec.Git, r.rec.Chrome)
	}
}

func TestRunFailsAPhonePageWithoutViewportMeta(t *testing.T) {
	r := runScenario(t, `{"viewports": ["phone", 1280], "steps": [{"goto": "/no-meta"}]}`)
	if exitCode(r.err) != ExitFailed || r.rec.Passed {
		t.Fatalf("exit %d, passed %v; want %d\n%s", exitCode(r.err), r.rec.Passed, ExitFailed, r.out)
	}
	c := r.check(t, "phone", "viewport-meta", "/no-meta")
	if c.OK || !strings.Contains(c.Detail, `no <meta name="viewport">`) {
		t.Errorf("viewport-meta = %+v", c)
	}
	if !strings.Contains(r.out, "FAIL  check viewport-meta on /no-meta") {
		t.Errorf("output doesn't show the failed check:\n%s", r.out)
	}
}

func TestRunNamesTheWidestOverflowingElement(t *testing.T) {
	r := runScenario(t, `{"viewports": ["phone"], "steps": [{"goto": "/wide"}]}`)
	if exitCode(r.err) != ExitFailed {
		t.Fatalf("exit %d, want %d\n%s", exitCode(r.err), ExitFailed, r.out)
	}
	c := r.check(t, "phone", "no-sideways-scroll", "/wide")
	if c.OK || !strings.Contains(c.Detail, "widest overflowing element: div#wide.banner (500px wide") {
		t.Errorf("no-sideways-scroll = %+v", c)
	}
}

// A wide table in a container that scrolls sideways is fine on a phone; the
// check must not flag it.
func TestRunAllowsOverflowInsideAScrollingContainer(t *testing.T) {
	r := runScenario(t, `{"viewports": ["phone"], "steps": [{"goto": "/scroller"}]}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
}

func TestRunStopsAtAFailedStepAndKeepsEvidence(t *testing.T) {
	r := runScenario(t, `{"viewports": [1280], "steps": [
		{"goto": "/new"},
		{"click": {"text": "Delete trip", "timeout_ms": 300}},
		{"screenshot": "never"}
	]}`)
	if exitCode(r.err) != ExitFailed {
		t.Fatalf("exit %d, want %d\n%s", exitCode(r.err), ExitFailed, r.out)
	}
	steps := r.viewport(t, "1280").Steps
	if len(steps) != 2 || steps[1].OK || !strings.Contains(steps[1].Error, "nothing matches") {
		t.Errorf("steps = %+v", steps)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "1280", "final.png")); err != nil {
		t.Errorf("no final screenshot after a failed step: %v", err)
	}
}

func TestRunCountsADoubleClickedRequest(t *testing.T) {
	scenario := func(page string) string {
		return `{
			"viewports": ["phone", 1280],
			"steps": [
				{"goto": "/` + page + `"},
				{"click": {"text": "Create trip", "clicks": 2}},
				{"wait_for": {"text": "Created"}}
			],
			"intercept": [{"method": "POST", "path": "/api/trips", "delay_ms": 1000}],
			"expect_requests": [{"method": "POST", "path": "/api/trips", "count": 1}]
		}`
	}

	r := runScenario(t, scenario("guarded"))
	if r.err != nil {
		t.Fatalf("a button that disables itself sent more than one request: %v\n%s", r.err, r.out)
	}
	for _, name := range []string{"phone", "1280"} {
		if c := r.check(t, name, "expect_requests", "POST /api/trips"); !c.OK || c.Detail != "1 matched, want 1" {
			t.Errorf("%s: expect_requests = %+v", name, c)
		}
		if c := r.check(t, name, "intercept", "POST /api/trips"); !c.OK {
			t.Errorf("%s: intercept = %+v", name, c)
		}
		var listed []string
		for _, req := range r.viewport(t, name).Requests {
			listed = append(listed, fmt.Sprintf("%s %s %s %d %s", req.Type, req.Method, req.Path, req.Status, req.Intercepted))
		}
		want := []string{"Document GET /guarded 200 ", "Fetch POST /api/trips 200 delayed 1000ms by intercept 1"}
		if strings.Join(listed, "|") != strings.Join(want, "|") {
			t.Errorf("%s: requests in run.json:\n got  %q\n want %q", name, listed, want)
		}
	}

	r = runScenario(t, scenario("unguarded"))
	if exitCode(r.err) != ExitFailed {
		t.Fatalf("exit %d, want %d: a double click on a button that stays enabled must fail count=1\n%s", exitCode(r.err), ExitFailed, r.out)
	}
	for _, name := range []string{"phone", "1280"} {
		if c := r.check(t, name, "expect_requests", "POST /api/trips"); c.OK || c.Detail != "2 matched, want 1" {
			t.Errorf("%s: expect_requests = %+v", name, c)
		}
	}
	if !strings.Contains(r.out, "FAIL  check expect_requests on POST /api/trips: 2 matched, want 1") {
		t.Errorf("output doesn't show the failed expectation:\n%s", r.out)
	}
}

func TestRunAnswersARequestWithAnError(t *testing.T) {
	r := runScenario(t, `{
		"viewports": [1280],
		"steps": [
			{"goto": "/guarded"},
			{"click": {"text": "Create trip"}},
			{"wait_for": {"text": "Couldn't create the trip: {\"error\": \"database is down\"}", "timeout_ms": 3000}}
		],
		"intercept": [{"path": "/api/trips", "status": 500, "body": "{\"error\": \"database is down\"}"}]
	}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
	reqs := r.viewport(t, "1280").Requests
	if len(reqs) != 2 || reqs[1].Status != 500 || reqs[1].Intercepted != "answered 500 by intercept 1" {
		t.Errorf("requests = %+v", reqs)
	}
}

// An intercept that matches nothing makes the scenario test nothing, so it fails.
func TestRunFailsAnInterceptThatMatchesNothing(t *testing.T) {
	r := runScenario(t, `{"viewports": [1280], "steps": [{"goto": "/guarded"}], "intercept": [{"path": "/api/trip", "delay_ms": 100}]}`)
	if exitCode(r.err) != ExitFailed {
		t.Fatalf("exit %d, want %d\n%s", exitCode(r.err), ExitFailed, r.out)
	}
	if c := r.check(t, "1280", "intercept", "/api/trip"); c.OK || !strings.Contains(c.Detail, "matched no request") {
		t.Errorf("intercept = %+v", c)
	}
}

// The console used to be read until the tab closed, which lost a 404 that
// answered just before the end. The 404 here answers after the last step.
func TestRunRecordsAConsoleErrorThatArrivesAtTheEnd(t *testing.T) {
	r := runScenario(t, `{"viewports": ["phone", 1280], "steps": [{"goto": "/late"}]}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
	for _, name := range []string{"phone", "1280"} {
		var console []string
		for _, c := range r.viewport(t, name).Console {
			console = append(console, c.Type+": "+c.Text+" "+c.URL)
		}
		if joined := strings.Join(console, "\n"); !strings.Contains(joined, "404") || !strings.Contains(joined, "/late-missing") {
			t.Errorf("%s: the late 404 isn't in the console entries:\n%s", name, joined)
		}
	}
}

// Each viewport runs in its own Chrome. When they shared one, the favicon
// was fetched once, so only the first viewport logged its 404.
func TestRunGivesEachViewportItsOwnChrome(t *testing.T) {
	r := runScenario(t, `{"viewports": ["phone", 1280], "steps": [{"goto": "/"}]}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
	for _, name := range []string{"phone", "1280"} {
		var console []string
		for _, c := range r.viewport(t, name).Console {
			console = append(console, c.Type+": "+c.Text+" "+c.URL)
		}
		if joined := strings.Join(console, "\n"); !strings.Contains(joined, "404") || !strings.Contains(joined, "/favicon.ico") {
			t.Errorf("%s: no favicon 404 in the console entries:\n%s", name, joined)
		}
	}
}

// Steps used to run as soon as the server's HTML arrived, before the page's
// script took over: the click submitted the form natively and the fill was
// reset. The scenario acts at once after goto, as an agent would.
func TestRunWaitsForALateHydratingPage(t *testing.T) {
	r := runScenario(t, `{
		"viewports": ["phone", 1280],
		"steps": [
			{"goto": "/hydrating"},
			{"fill": {"label": "Trip name", "value": "Lisbon"}},
			{"click": {"text": "Create trip"}},
			{"wait_for": {"text": "Created Lisbon", "timeout_ms": 3000}}
		],
		"expect_requests": [
			{"method": "POST", "path": "/api/trips", "count": 1},
			{"method": "GET", "path": "/hydrating", "count": 1}
		]
	}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
}

// fill used to type into every field. Typing into a date input does nothing
// in Chrome, yet the step reported ok and the framework never saw a value
// (found on a Solid app); a <select> was refused.
func TestRunFillsDateTimeAndSelectInputsTheFrameworkSees(t *testing.T) {
	r := runScenario(t, `{
		"viewports": ["phone", 1280],
		"steps": [
			{"goto": "/controlled"},
			{"fill": {"label": "Start date", "value": "2027-06-01"}},
			{"fill": {"label": "Meet at", "value": "09:30"}},
			{"fill": {"label": "Currency", "value": "eur"}},
			{"fill": {"label": "Guests", "value": "4"}},
			{"click": {"text": "Create trip"}},
			{"wait_for": {"text": "Created 2027-06-01 09:30 eur 4", "timeout_ms": 3000}},
			{"fill": {"label": "Currency", "value": "US dollar"}},
			{"click": {"text": "Create trip"}},
			{"wait_for": {"text": "Created 2027-06-01 09:30 usd 4", "timeout_ms": 3000}}
		]
	}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
}

// A fill used to report ok whatever the field held afterwards.
func TestRunFailsAFillWhoseValueDoesNotStick(t *testing.T) {
	for _, c := range []struct{ fill, want string }{
		{`{"label": "Guests", "value": "two"}`, `shows "" after the fill, not "two"`},
		{`{"label": "Start date", "value": "06/01/2027"}`, `<input type=date> takes its value as yyyy-mm-dd, like 2027-06-01`},
		{`{"label": "Currency", "value": "yen"}`, `has no option with the value or text "yen"`},
	} {
		r := runScenario(t, `{"viewports": [1280], "steps": [{"goto": "/controlled"}, {"fill": `+c.fill+`}]}`)
		if exitCode(r.err) != ExitFailed {
			t.Fatalf("fill %s: exit %d, want %d\n%s", c.fill, exitCode(r.err), ExitFailed, r.out)
		}
		steps := r.viewport(t, "1280").Steps
		if len(steps) != 2 || steps[1].OK || !strings.Contains(steps[1].Error, c.want) {
			t.Errorf("fill %s: steps = %+v, want an error with %q", c.fill, steps, c.want)
		}
	}
}

func TestShowAndRerunAStoredRun(t *testing.T) {
	r := runScenario(t, `{"viewports": ["phone"], "steps": [{"goto": "/new"}, {"screenshot": "form"}]}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
	repo := filepath.Dir(filepath.Dir(filepath.Dir(r.dir))) // <repo>/.git/unslop-evidence/<id>
	id := r.rec.ID

	var shown bytes.Buffer
	if err := Show(repo, id, &shown); err != nil {
		t.Fatalf("show: %v\n%s", err, shown.String())
	}
	vp := r.viewport(t, "phone")
	for _, want := range []string{
		"browse: run " + id, "ok    1 goto /new", "ok    check viewport-meta on /new",
		"phone/final.png sha256:" + vp.Files["final.png"], "phone/form.png sha256:" + vp.Files["form.png"],
		"git: " + r.rec.Git.Head + ", clean", "browse: passed",
	} {
		if !strings.Contains(shown.String(), want) {
			t.Errorf("show output lacks %q:\n%s", want, shown.String())
		}
	}

	rerunDir, err := Rerun(context.Background(), id, Options{Dir: repo, URL: r.rec.URL, Chrome: requireChrome(t), Version: "test", Out: &bytes.Buffer{}})
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	var again Record
	data, err := os.ReadFile(filepath.Join(rerunDir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &again); err != nil {
		t.Fatal(err)
	}
	if again.ID == id || again.RerunOf != id || !again.Passed || len(again.Viewports[0].Steps) != 2 {
		t.Errorf("rerun record: id %s, rerun_of %s, passed %v, steps %+v", again.ID, again.RerunOf, again.Passed, again.Viewports[0].Steps)
	}

	writeFile(t, filepath.Join(r.dir, "phone", "form.png"), "not the screenshot")
	shown.Reset()
	if err := Show(repo, id, &shown); exitCode(err) != ExitFailed || !strings.Contains(shown.String(), "CHANGED  phone/form.png") {
		t.Errorf("show after a file changed: exit %d, want %d\n%s", exitCode(err), ExitFailed, shown.String())
	}
}

func TestShowRejectsBadRunIDs(t *testing.T) {
	repo := gitRepo(t)
	for _, id := range []string{"../../etc", "20261219-213356", "20261219-213356-a1b2c3"} {
		if err := Show(repo, id, &bytes.Buffer{}); exitCode(err) != ExitUsage {
			t.Errorf("show %q: %v, want exit %d", id, err, ExitUsage)
		}
	}
}

// fakeTB records whether a test helper failed or skipped.
type fakeTB struct {
	testing.TB
	failed, skipped bool
	message         string
}

func (f *fakeTB) Helper() {}
func (f *fakeTB) Fatalf(format string, args ...any) {
	f.failed, f.message = true, fmt.Sprintf(format, args...)
	runtime.Goexit()
}
func (f *fakeTB) Skipf(format string, args ...any) {
	f.skipped, f.message = true, fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func TestBrowserTestsFailInCIWithoutChrome(t *testing.T) {
	t.Setenv("UNSLOP_CHROME", filepath.Join(t.TempDir(), "no-chrome"))
	run := func() *fakeTB {
		f := &fakeTB{}
		done := make(chan struct{})
		go func() {
			defer close(done)
			requireChrome(f)
		}()
		<-done
		return f
	}

	t.Setenv("CI", "true")
	if f := run(); !f.failed || !strings.Contains(f.message, "CI is set") {
		t.Errorf("in CI without Chrome: failed %v, skipped %v, %q; want a failure", f.failed, f.skipped, f.message)
	}
	t.Setenv("CI", "")
	if f := run(); !f.skipped || f.failed {
		t.Errorf("outside CI without Chrome: failed %v, skipped %v; want a skip", f.failed, f.skipped)
	}
}

func TestRunFailsClearlyWhenNothingAnswers(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	path := filepath.Join(t.TempDir(), "scenario.json")
	writeFile(t, path, `{"viewports": ["phone"], "steps": [{"goto": "/"}]}`)
	executable, err := os.Executable() // any executable file passes as Chrome: it's never started
	if err != nil {
		t.Fatal(err)
	}

	_, err = Run(context.Background(), Options{Dir: gitRepo(t), URL: "http://" + addr, Scenario: path, Chrome: executable, Out: &bytes.Buffer{}})
	if exitCode(err) != ExitMissing || !strings.Contains(err.Error(), "devserver.sh start") {
		t.Errorf("err = %v, want exit %d pointing at devserver.sh", err, ExitMissing)
	}
}

func TestRunPassesEveryKindOfExpect(t *testing.T) {
	r := runScenario(t, `{
		"viewports": [1280],
		"steps": [
			{"goto": "/invite"},
			{"expect": {"label": "Your name"}},
			{"expect": {"selector": "#nowhere", "absent": true}},
			{"expect": {"selector": "#gone", "absent": true}},
			{"expect": {"label": "Your name", "attribute": {"name": "aria-invalid", "value": "false"}}},
			{"click": {"text": "Join"}},
			{"expect": {"label": "Your name", "attribute": {"name": "aria-invalid", "value": "true"}}},
			{"expect": {"selector": "#members", "contains": "Ann (admin)"}},
			{"expect": {"text": "Copy link", "width": 120, "height": 40}},
			{"expect": {"text": "Copy link", "width": 120.8}}
		]
	}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
}

func TestRunFailsEachKindOfExpectSayingWhatItFound(t *testing.T) {
	for _, c := range []struct{ expect, want string }{
		{`{"selector": "#nowhere"}`, "nothing matches"},
		{`{"selector": "#members", "absent": true}`, "p#members is there and visible"},
		{`{"label": "Your name", "attribute": {"name": "aria-invalid", "value": "true"}}`, `input#name has aria-invalid="false", not "true"`},
		{`{"selector": "#members", "attribute": {"name": "title", "value": "Members"}}`, `p#members has no title attribute, want "Members"`},
		{`{"selector": "#members", "contains": "Ben (admin)"}`, `p#members shows "Ann (admin)", which doesn't contain "Ben (admin)"`},
		{`{"text": "Copy link", "width": 100}`, "button#copy is 120px wide and 40px high, want width 100px (within 1px)"},
		{`{"text": "Copy link", "width": 120, "height": 30}`, "button#copy is 120px wide and 40px high, want width 120px and height 30px (within 1px)"},
	} {
		r := runScenario(t, `{"viewports": [1280], "steps": [{"goto": "/invite"}, {"expect": `+c.expect[:len(c.expect)-1]+`, "timeout_ms": 300}}]}`)
		if exitCode(r.err) != ExitFailed {
			t.Fatalf("expect %s: exit %d, want %d\n%s", c.expect, exitCode(r.err), ExitFailed, r.out)
		}
		steps := r.viewport(t, "1280").Steps
		if len(steps) != 2 || steps[1].OK || !strings.Contains(steps[1].Error, c.want) {
			t.Errorf("expect %s: steps = %+v, want an error with %q", c.expect, steps, c.want)
		}
	}
}

// Agents read a join link with curl, outside the browser, because a
// scenario couldn't carry a value from one step to another.
func TestRunReadsValuesIntoVariablesForLaterSteps(t *testing.T) {
	r := runScenario(t, `{
		"viewports": ["phone", 1280],
		"steps": [
			{"goto": "/invite"},
			{"read": {"label": "Join link", "into": "link"}},
			{"read": {"selector": "#members", "attribute": "data-trip", "into": "trip"}},
			{"read": {"selector": "#members", "into": "owner"}},
			{"fill": {"label": "Your name", "value": "Ben, invited by {{owner}}"}},
			{"expect": {"selector": "#members", "contains": "{{owner}}"}},
			{"goto": "{{link}}"},
			{"wait_for": {"text": "Trip: {{trip}}"}}
		]
	}`)
	if r.err != nil {
		t.Fatalf("run failed: %v\n%s", r.err, r.out)
	}
	for _, name := range []string{"phone", "1280"} {
		vp := r.viewport(t, name)
		link := r.rec.URL + "/trips/lisbon"
		if vp.Steps[1].Note != `link = "`+link+`"` || vp.Steps[3].Note != `owner = "Ann (admin)"` || vp.Steps[6].Note != "opened "+link {
			t.Errorf("%s: notes don't show what was read and opened: %+v", name, vp.Steps)
		}
		if !strings.HasSuffix(vp.FinalURL, "/trips/lisbon") {
			t.Errorf("%s: final URL %s", name, vp.FinalURL)
		}
	}
}

func TestRunRefusesAGotoToAnotherOrigin(t *testing.T) {
	r := runScenario(t, `{"viewports": [1280], "steps": [
		{"goto": "/invite"},
		{"read": {"label": "Other link", "into": "other"}},
		{"goto": "{{other}}"}
	]}`)
	if exitCode(r.err) != ExitFailed {
		t.Fatalf("exit %d, want %d\n%s", exitCode(r.err), ExitFailed, r.out)
	}
	vp := r.viewport(t, "1280")
	want := `goto "http://example.com/trips/lisbon" isn't on the dev server's origin ` + r.rec.URL
	if len(vp.Steps) != 3 || vp.Steps[2].OK || !strings.Contains(vp.Steps[2].Error, want) {
		t.Errorf("steps = %+v, want an error with %q", vp.Steps, want)
	}
	for _, req := range vp.Requests {
		if req.Path != "/invite" {
			t.Errorf("a request left the invite page: %+v", req)
		}
	}
}
