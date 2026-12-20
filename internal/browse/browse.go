// Package browse runs a scenario against the local dev server in headless
// Chrome and keeps the evidence: run.json, page text and screenshots.
package browse

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/chromedp"
)

// Exit codes of `unslop browse run`.
const (
	ExitFailed  = 1 // a step or check failed
	ExitUsage   = 2 // bad arguments or scenario
	ExitMissing = 3 // something it needs is missing: Chrome, git, the dev server
)

// ExitError is an error with the exit code the command should end with.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

func exitError(code int, format string, args ...any) error {
	return &ExitError{Code: code, Err: fmt.Errorf(format, args...)}
}

// Options for Run.
type Options struct {
	Dir      string    // a directory in the git repo; evidence goes in its git common dir
	URL      string    // the dev server's URL, as devserver.sh prints it
	Scenario string    // path to the scenario JSON file
	Chrome   string    // Chrome to run (UNSLOP_CHROME); empty looks in the usual places
	Version  string    // unslop version, recorded in run.json
	Out      io.Writer // progress and the summary
}

// Run runs the scenario at each viewport, writes the evidence and returns
// where it is. A failed step or check returns an *ExitError with ExitFailed,
// after the evidence is written.
func Run(ctx context.Context, opts Options) (string, error) {
	raw, err := os.ReadFile(opts.Scenario)
	if err != nil {
		return "", exitError(ExitUsage, "can't read the scenario: %w", err)
	}
	return execute(ctx, opts, raw, opts.Scenario, "")
}

// Rerun runs the scenario stored in run.json of the run id again, against
// opts.URL, as a new run. opts.Scenario is not used.
func Rerun(ctx context.Context, id string, opts Options) (string, error) {
	rec, _, err := loadRecord(opts.Dir, id)
	if err != nil {
		return "", err
	}
	return execute(ctx, opts, rec.Scenario, "the scenario of run "+id, id)
}

func execute(ctx context.Context, opts Options, raw []byte, source, rerunOf string) (string, error) {
	origin, err := CheckServerURL(opts.URL)
	if err != nil {
		return "", &ExitError{Code: ExitUsage, Err: err}
	}
	sc, err := ParseScenario(raw)
	if err != nil {
		return "", exitError(ExitUsage, "%s: %w", source, err)
	}
	chrome, err := FindChrome(opts.Chrome)
	if err != nil {
		return "", err
	}
	root, err := EvidenceRoot(opts.Dir)
	if err != nil {
		return "", err
	}
	if err := serverAnswers(ctx, origin); err != nil {
		return "", err
	}

	id, err := runID()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	rec := Record{
		ID:       id,
		URL:      origin,
		Started:  time.Now().UTC(),
		Unslop:   opts.Version,
		Git:      gitState(opts.Dir),
		Scenario: json.RawMessage(raw),
		RerunOf:  rerunOf,
	}
	fmt.Fprintf(opts.Out, "browse: run %s against %s\n", id, origin)
	if rerunOf != "" {
		fmt.Fprintf(opts.Out, "rerun of %s\n", rerunOf)
	}

	for _, vp := range sc.Viewports {
		browserCtx, stopChrome, product, err := startChrome(ctx, chrome)
		if err != nil {
			return "", err
		}
		rec.Chrome = product
		res := runViewport(browserCtx, origin, vp, sc, filepath.Join(dir, vp.Name))
		stopChrome()
		rec.Viewports = append(rec.Viewports, res)
		printViewport(opts.Out, res)
	}
	rec.Finished = time.Now().UTC()
	failures := rec.failures()
	rec.Passed = failures == 0

	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "run.json"), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	fmt.Fprintf(opts.Out, "evidence: %s\n", dir)
	if failures > 0 {
		return dir, exitError(ExitFailed, "failed: %d steps, checks or captures; run.json in the evidence folder has the details", failures)
	}
	fmt.Fprintln(opts.Out, "browse: passed")
	return dir, nil
}

// startChrome starts a Chrome of its own for one viewport, with a new
// temporary profile that chromedp deletes when it stops, so nothing (cookies,
// caches, favicon fetches) carries over from another viewport.
func startChrome(ctx context.Context, chrome string) (context.Context, context.CancelFunc, string, error) {
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome))...)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	stop := func() {
		cancelBrowser()
		cancelAlloc()
	}
	version, err := chromedp.CallBrowser(browserCtx, browser.GetVersion, cdp.Empty{})
	if err != nil {
		stop()
		return nil, nil, "", exitError(ExitMissing, "starting %s failed: %w", chrome, err)
	}
	return browserCtx, stop, version.Product, nil
}

// FindChrome returns the Chrome or Chromium to run: the given path, or the
// first one found in the usual places. It never downloads a browser.
func FindChrome(given string) (string, error) {
	if given != "" {
		info, err := os.Stat(given)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			return "", exitError(ExitMissing, "UNSLOP_CHROME is %s, which isn't an executable file", given)
		}
		return given, nil
	}
	candidates := []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"}
	if goruntime.GOOS == "darwin" {
		candidates = append([]string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		}, candidates...)
	}
	for _, c := range candidates {
		if found, err := exec.LookPath(c); err == nil {
			return found, nil
		}
	}
	return "", exitError(ExitMissing, "no Chrome or Chromium found (looked for %s). Install Google Chrome or Chromium, or set UNSLOP_CHROME to its path", strings.Join(candidates, ", "))
}

// EvidenceRoot is unslop-evidence/ in the repo's git common dir: outside the
// work tree, so git never shows or commits it, and shared by every worktree,
// so a reviewer in another worktree finds the run.
func EvidenceRoot(dir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", exitError(ExitMissing, "%s is not inside a git repository; browse keeps its evidence in the repo's git dir", dir)
	}
	return filepath.Join(strings.TrimSpace(string(out)), "unslop-evidence"), nil
}

func serverAnswers(ctx context.Context, origin string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return exitError(ExitMissing, "nothing answers at %s (%v). Start the dev server with .claude/skills/unslop-verify/bin/devserver.sh start and pass the URL it prints", origin, err)
	}
	return resp.Body.Close()
}

func runID() (string, error) {
	b := make([]byte, 3)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b), nil
}

// Record is run.json.
type Record struct {
	ID        string           `json:"id"`
	URL       string           `json:"url"`
	Started   time.Time        `json:"started"`
	Finished  time.Time        `json:"finished"`
	Passed    bool             `json:"passed"`
	Unslop    string           `json:"unslop"`
	Chrome    string           `json:"chrome"`
	Git       GitState         `json:"git"`
	Scenario  json.RawMessage  `json:"scenario"`
	RerunOf   string           `json:"rerun_of,omitempty"` // the run whose scenario this one ran again
	Viewports []ViewportResult `json:"viewports"`
}

func (r Record) failures() int {
	n := 0
	for _, vp := range r.Viewports {
		for _, s := range vp.Steps {
			if !s.OK {
				n++
			}
		}
		for _, c := range vp.Checks {
			if !c.OK {
				n++
			}
		}
		n += len(vp.Errors)
	}
	return n
}

// GitState ties a run to the code it ran against.
type GitState struct {
	Head       string `json:"head"`                  // empty before the first commit
	Dirty      bool   `json:"dirty"`                 // uncommitted changes, untracked files included
	DiffSHA256 string `json:"diff_sha256,omitempty"` // of `git diff HEAD`, when dirty
}

func gitState(dir string) GitState {
	git := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		return cmd.Output()
	}
	var st GitState
	if head, err := git("rev-parse", "--verify", "-q", "HEAD"); err == nil {
		st.Head = strings.TrimSpace(string(head))
	}
	if status, err := git("status", "--porcelain"); err == nil {
		st.Dirty = len(status) > 0
	}
	if st.Dirty && st.Head != "" {
		if diff, err := git("diff", "HEAD"); err == nil {
			st.DiffSHA256 = sha256Hex(diff)
		}
	}
	return st
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ViewportResult is what happened at one viewport.
type ViewportResult struct {
	Name     string            `json:"name"`
	Width    int64             `json:"width"`
	Height   int64             `json:"height"`
	Mobile   bool              `json:"mobile"`
	Steps    []StepResult      `json:"steps"`
	Checks   []CheckResult     `json:"checks"`
	Console  []ConsoleEntry    `json:"console"`
	Requests []RequestEntry    `json:"requests"`
	FinalURL string            `json:"final_url"`
	Files    map[string]string `json:"files"` // file name in the viewport folder -> sha256
	Errors   []string          `json:"errors,omitempty"`
}

// StepResult is one step's outcome.
type StepResult struct {
	N      int    `json:"n"`
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	MS     int64  `json:"ms"`
	Status int64  `json:"status,omitempty"` // HTTP status of a goto
	File   string `json:"file,omitempty"`   // a screenshot's file
	Note   string `json:"note,omitempty"`   // something worth knowing about a step that passed
	Error  string `json:"error,omitempty"`
}

// CheckResult is a phone-width check on one page path.
type CheckResult struct {
	Check  string `json:"check"`
	Path   string `json:"path"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// ConsoleEntry is a console error or an uncaught exception.
type ConsoleEntry struct {
	Type   string `json:"type"`
	Text   string `json:"text"`
	URL    string `json:"url,omitempty"`
	Line   int64  `json:"line,omitempty"`
	Column int64  `json:"column,omitempty"`
}

func printViewport(w io.Writer, res ViewportResult) {
	vp := Viewport{Name: res.Name, Width: res.Width, Height: res.Height, Mobile: res.Mobile}
	fmt.Fprintln(w, vp)
	for _, s := range res.Steps {
		switch {
		case s.OK && s.Note != "":
			fmt.Fprintf(w, "  ok    %d %s (%dms; %s)\n", s.N, s.Step, s.MS, s.Note)
		case s.OK:
			fmt.Fprintf(w, "  ok    %d %s (%dms)\n", s.N, s.Step, s.MS)
		default:
			fmt.Fprintf(w, "  FAIL  %d %s: %s\n", s.N, s.Step, s.Error)
		}
	}
	for _, c := range res.Checks {
		if c.OK {
			fmt.Fprintf(w, "  ok    check %s on %s\n", c.Check, c.Path)
		} else {
			fmt.Fprintf(w, "  FAIL  check %s on %s: %s\n", c.Check, c.Path, c.Detail)
		}
	}
	for _, e := range res.Errors {
		fmt.Fprintf(w, "  FAIL  %s\n", e)
	}
	if n := len(res.Console); n > 0 {
		fmt.Fprintf(w, "  console errors and exceptions: %d, first: %s\n", n, res.Console[0].Text)
	}
	for _, name := range []string{"page.txt", "final.png"} {
		if sum, ok := res.Files[name]; ok {
			fmt.Fprintf(w, "  %s/%s sha256:%s\n", vp.Name, name, sum)
		}
	}
	for _, s := range res.Steps {
		if s.File != "" {
			fmt.Fprintf(w, "  %s/%s sha256:%s\n", vp.Name, s.File, res.Files[s.File])
		}
	}
}

// writeEvidence writes a file into the viewport folder and records its hash.
func (res *ViewportResult) writeEvidence(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return err
	}
	res.Files[name] = sha256Hex(data)
	return nil
}

// poll calls try until it returns nil or a *finalError, or timeout passes.
// Any other error means "not yet" (an element not there yet, a page still
// navigating); after the timeout, the last one says why.
func poll(ctx context.Context, timeout time.Duration, try func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		err := try(ctx)
		if err == nil {
			return nil
		}
		var final *finalError
		if errors.As(err, &final) {
			return final.err
		}
		if last == nil || !errors.Is(err, context.DeadlineExceeded) {
			last = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("gave up after %s: %w", timeout, last)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// finalError stops poll at once: waiting won't fix it.
type finalError struct{ err error }

func (e *finalError) Error() string { return e.err.Error() }
