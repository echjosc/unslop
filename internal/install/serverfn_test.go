package install

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// These tests run the tanstack-start-cloudflare stack's serverfn.sh against a
// fake dev server, in an app whose node_modules holds stand-ins for seroval
// and router-core: the fake seroval wraps values in {"fake": ...}. The real
// packages are exercised by verifying on a TanStack Start app.

const serverFnSource = `import { createServerFn } from "@tanstack/react-start";

export const joinTrip = createServerFn({ method: "POST" })
	.validator((data) => data)
	.handler(async () => ({ tripId: "t1" }));

export const getTrip = createServerFn({
	method: "GET",
}).handler(async () => ({}));
`

// serverFnApp installs the stack into a git repo with one server-function file
// and, when withPackages is set, fake TanStack Start packages.
func serverFnApp(t *testing.T, withPackages bool) string {
	t.Helper()
	requireTools(t, "bash", "git")
	if _, err := exec.LookPath("node"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI is set, so the serverfn.sh tests must run, but: %v", err)
		}
		t.Skipf("no node: %v", err)
	}
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	mustRun(t, opts)
	gitIn(t, dir, "init", "-q")
	writeRepoFile(t, dir, "src/trips/trips.functions.ts", serverFnSource)
	if !withPackages {
		return dir
	}
	pkg := func(name, exports string) {
		writeRepoFile(t, dir, "node_modules/"+name+"/package.json", `{"name": "`+name+`", "type": "module", "exports": `+exports+`}`)
	}
	pkg("@tanstack/react-start", `"./index.js"`)
	writeRepoFile(t, dir, "node_modules/@tanstack/react-start/index.js", "export {};\n")
	pkg("@tanstack/start-client-core", `"./index.js"`)
	writeRepoFile(t, dir, "node_modules/@tanstack/start-client-core/index.js", "export {};\n")
	pkg("seroval", `"./index.js"`)
	writeRepoFile(t, dir, "node_modules/seroval/index.js", `export async function toJSONAsync(value) { return { fake: value }; }
export function fromCrossJSON(json) {
	if ("error" in json.fake) return { error: new Error(json.fake.error) };
	return json.fake;
}
`)
	pkg("@tanstack/router-core", `{"./ssr/client": "./ssr-client.js"}`)
	writeRepoFile(t, dir, "node_modules/@tanstack/router-core/ssr-client.js", "export function createDefaultSerovalPlugins() { return []; }\n")
	return dir
}

// fakeDevServer answers every request with status, TanStack's serialized
// headers and body, and records the requests it got.
type fakeDevServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
}

func newFakeDevServer(t *testing.T, status int, body string) *fakeDevServer {
	t.Helper()
	f := &fakeDevServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, r)
		f.bodies = append(f.bodies, string(b))
		f.mu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.Header().Set("x-tss-serialized", "true")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.Close)
	return f
}

// recorded returns the requests and bodies the server got so far.
func (f *fakeDevServer) recorded() ([]*http.Request, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, f.bodies
}

func runServerFnSh(t *testing.T, dir string, args ...string) (out string, code int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(dir, ".claude/skills/unslop-verify/bin/serverfn.sh"), args...)
	cmd.Dir = dir
	b, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(b), code
}

// devServerFnID is the id TanStack Start's dev server gives a function in
// src/trips/trips.functions.ts: the same JSON, byte for byte, in base64url.
func devServerFnID(export string) string {
	id := `{"file":"/src/trips/trips.functions.ts?tss-serverfn-split","export":"` + export + `_createServerFn_handler"}`
	return base64.RawURLEncoding.EncodeToString([]byte(id))
}

// On tripmates, agents took a refused call for a success three times: TanStack
// Start answers HTTP 200 with the error inside the serialized body.
func TestServerFnShReportsARefusedCallAsAnErrorDespiteStatus200(t *testing.T) {
	dir := serverFnApp(t, true)
	server := newFakeDevServer(t, 200, `{"fake": {"error": "Invite not found"}}`)
	out, code := runServerFnSh(t, dir, "--url", server.URL, "joinTrip", `{"inviteToken": "nope", "memberName": "Ben"}`)
	if code != 1 || !strings.Contains(out, "status: 200\n") || !strings.Contains(out, "error: Error: Invite not found\n") {
		t.Fatalf("exit %d, want 1 with the error, output:\n%s", code, out)
	}
	requests, bodies := server.recorded()
	if len(requests) != 1 {
		t.Fatalf("got %d requests, want 1", len(requests))
	}
	r := requests[0]
	if r.Method != "POST" || r.URL.Path != "/_serverFn/"+devServerFnID("joinTrip") {
		t.Errorf("request %s %s, want POST /_serverFn/%s", r.Method, r.URL.Path, devServerFnID("joinTrip"))
	}
	for header, want := range map[string]string{
		"Origin":         server.URL,
		"Sec-Fetch-Site": "same-origin",
		"X-Tsr-Serverfn": "true",
		"Content-Type":   "application/json",
	} {
		if got := r.Header.Get(header); got != want {
			t.Errorf("header %s = %q, want %q", header, got, want)
		}
	}
	if want := `{"fake":{"data":{"inviteToken":"nope","memberName":"Ben"}}}`; bodies[0] != want {
		t.Errorf("body %s, want the encoded input %s", bodies[0], want)
	}
}

func TestServerFnShSendsAGETsInputAsPayloadAndPrintsTheResult(t *testing.T) {
	dir := serverFnApp(t, true)
	server := newFakeDevServer(t, 200, `{"fake": {"result": {"name": "Lisbon", "members": ["Ann"]}}}`)
	out, code := runServerFnSh(t, dir, "--url", server.URL+"/", "getTrip", `{"tripId": 42}`)
	if code != 0 || !strings.Contains(out, "status: 200\n") || !strings.Contains(out, `"name": "Lisbon"`) {
		t.Fatalf("exit %d, want 0 with the result, output:\n%s", code, out)
	}
	requests, _ := server.recorded()
	if len(requests) != 1 {
		t.Fatalf("got %d requests, want 1", len(requests))
	}
	r := requests[0]
	if r.Method != "GET" || r.URL.Path != "/_serverFn/"+devServerFnID("getTrip") {
		t.Errorf("request %s %s, want GET /_serverFn/%s", r.Method, r.URL.Path, devServerFnID("getTrip"))
	}
	if got, want := r.URL.Query().Get("payload"), `{"fake":{"data":{"tripId":42}}}`; got != want {
		t.Errorf("payload %s, want %s", got, want)
	}
}

func TestServerFnShReportsAnHTTPErrorStatus(t *testing.T) {
	dir := serverFnApp(t, true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "expected POST method. Got GET", http.StatusMethodNotAllowed)
	}))
	t.Cleanup(server.Close)
	out, code := runServerFnSh(t, dir, "--url", server.URL, "joinTrip", `{}`)
	if code != 1 || !strings.Contains(out, "status: 405\n") || !strings.Contains(out, "expected POST method. Got GET") {
		t.Errorf("exit %d, want 1 with the status and body, output:\n%s", code, out)
	}
}

// serverfn.sh is allow-listed, and an allow rule matches by prefix, so its
// arguments must stay data: never run, and never sent anywhere but the local
// dev server.
func TestServerFnShTreatsArgumentsAsData(t *testing.T) {
	dir := serverFnApp(t, true)
	server := newFakeDevServer(t, 200, `{"fake": {"result": null}}`)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--url", server.URL, "$(touch pwned)"}, `isn't a function name`},
		{[]string{"--url", server.URL, "joinTrip", `{"a": 1}; touch pwned2`}, "isn't valid JSON"},
		{[]string{"--url", "http://example.com", "joinTrip"}, "isn't the local dev server"},
		{[]string{"--url", "https://localhost:3000", "joinTrip"}, "isn't the local dev server"},
		{[]string{"--url", "http://user@localhost:3000", "joinTrip"}, "isn't the local dev server"},
		{[]string{"--url", server.URL, "createTrip"}, "no 'export const createTrip = createServerFn(' under src/"},
		{[]string{"joinTrip"}, "--url is required"},
	} {
		out, code := runServerFnSh(t, dir, c.args...)
		if code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%q: exit %d, want 2 and %q, output:\n%s", c.args, code, c.want, out)
		}
	}
	for _, f := range []string{"pwned", "pwned2"} {
		if exists(filepath.Join(dir, f)) {
			t.Errorf("an argument ran as a command: %s exists", f)
		}
	}
	if requests, _ := server.recorded(); len(requests) != 0 {
		t.Errorf("bad arguments still sent %d requests", len(requests))
	}
}

func TestServerFnShFailsClearlyWithoutTheAppsPackages(t *testing.T) {
	dir := serverFnApp(t, false)
	out, code := runServerFnSh(t, dir, "--url", "http://localhost:3000", "joinTrip", `{}`)
	if code != 3 || !strings.Contains(out, "none of @tanstack/react-start, @tanstack/solid-start, @tanstack/vue-start is installed") || !strings.Contains(out, "run 'just setup'") {
		t.Errorf("exit %d, want 3 naming the missing packages, output:\n%s", code, out)
	}
}

func TestServerFnShFailsClearlyWithoutADevServer(t *testing.T) {
	dir := serverFnApp(t, true)
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	out, code := runServerFnSh(t, dir, "--url", url, "joinTrip", `{}`)
	if code != 3 || !strings.Contains(out, "nothing answered at "+url) || !strings.Contains(out, "devserver.sh start") {
		t.Errorf("exit %d, want 3 pointing at devserver.sh, output:\n%s", code, out)
	}
}

func TestServerFnShUsage(t *testing.T) {
	dir := serverFnApp(t, false)
	out, code := runServerFnSh(t, dir, "--help")
	if code != 0 || !strings.Contains(out, "serverfn.sh --url URL NAME [INPUT-JSON]") {
		t.Errorf("--help: exit %d, output:\n%s", code, out)
	}
	if _, code := runServerFnSh(t, dir); code != 2 {
		t.Errorf("no arguments: exit %d, want 2", code)
	}
}
