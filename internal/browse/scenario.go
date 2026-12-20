package browse

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Scenario is what an agent asks for: the widths to check and the steps to
// run at each one. Steps are data: nothing in a scenario is ever run as a
// command or as page JavaScript.
type Scenario struct {
	Viewports      []Viewport      `json:"viewports"`
	Steps          []Step          `json:"steps"`
	Intercept      []Intercept     `json:"intercept"`
	ExpectRequests []ExpectRequest `json:"expect_requests"`
}

// RequestMatch picks requests to the dev server: Path is a pattern where *
// matches one path segment; Method and Contains are optional. Contains is
// text the request's path or query must hold, after URL decoding; path
// segments and query values that are base64 or base64url text are decoded
// too, so it finds a function name inside an encoded RPC id.
type RequestMatch struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Contains string `json:"contains"`
}

// Intercept delays the matching requests by DelayMS, answers them with
// Status and Body instead of the server, or both. The first intercept that
// matches a request handles it.
type Intercept struct {
	RequestMatch
	DelayMS int     `json:"delay_ms"`
	Status  int     `json:"status"`
	Body    *string `json:"body"`
}

// ExpectRequest says how many matching requests each viewport's run makes.
type ExpectRequest struct {
	RequestMatch
	Count *int `json:"count"`
}

// Viewport is "phone" (375x812, mobile emulation and touch) or a desktop width.
type Viewport struct {
	Name   string
	Width  int64
	Height int64
	Scale  float64
	Mobile bool
}

func (v *Viewport) UnmarshalJSON(b []byte) error {
	var width int64
	if err := json.Unmarshal(b, &width); err == nil {
		if width < 200 || width > 3840 {
			return fmt.Errorf("viewport width %d is outside 200-3840", width)
		}
		*v = Viewport{Name: fmt.Sprint(width), Width: width, Height: 800, Scale: 1}
		return nil
	}
	var name string
	if err := json.Unmarshal(b, &name); err != nil || name != "phone" {
		return fmt.Errorf(`viewport %s is not "phone" or a width in pixels`, b)
	}
	*v = Viewport{Name: "phone", Width: 375, Height: 812, Scale: 3, Mobile: true}
	return nil
}

func (v Viewport) String() string {
	if v.Mobile {
		return fmt.Sprintf("%s (%dx%d, mobile)", v.Name, v.Width, v.Height)
	}
	return fmt.Sprintf("%s (%dx%d)", v.Name, v.Width, v.Height)
}

// Step is one action. Exactly one of its fields is set.
type Step struct {
	Goto       *string  `json:"goto"`
	Fill       *Fill    `json:"fill"`
	Click      *Click   `json:"click"`
	WaitFor    *WaitFor `json:"wait_for"`
	Screenshot *string  `json:"screenshot"`
}

// Element finds one element: by CSS selector, by its label (a <label> or
// aria-label), or by the text of a button or link. Exactly one is set.
type Element struct {
	Selector  string `json:"selector"`
	Label     string `json:"label"`
	Text      string `json:"text"`
	TimeoutMS int    `json:"timeout_ms"`
}

// Click clicks the element Clicks times (default 1) in quick succession,
// like a user double-clicking: after the first click it doesn't wait for the
// element again, so a click on a button that disabled itself does nothing.
type Click struct {
	Element
	Clicks int `json:"clicks"`
}

// Fill types Value into the element, replacing what's there.
type Fill struct {
	Element
	Value *string `json:"value"`
}

// WaitFor waits until the page's path matches Path (where * matches one path
// segment) or the page shows Text. Exactly one is set.
type WaitFor struct {
	Path      string `json:"path"`
	Text      string `json:"text"`
	TimeoutMS int    `json:"timeout_ms"`
}

var screenshotName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ParseScenario reads and checks a scenario. Every error names what to fix.
func ParseScenario(data []byte) (Scenario, error) {
	var sc Scenario
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return sc, err
	}
	if dec.More() {
		return sc, errors.New("more than one JSON value; a scenario is one object")
	}
	if len(sc.Viewports) == 0 {
		return sc, errors.New(`no viewports; add for example "viewports": ["phone", 1280]`)
	}
	seen := map[string]bool{}
	for _, v := range sc.Viewports {
		if seen[v.Name] {
			return sc, fmt.Errorf("viewport %s is listed twice", v.Name)
		}
		seen[v.Name] = true
	}
	if len(sc.Steps) == 0 {
		return sc, errors.New(`no steps; start with {"goto": "/"}`)
	}
	shots := map[string]bool{"final": true}
	for i, step := range sc.Steps {
		if err := step.check(shots); err != nil {
			return sc, fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	for i, in := range sc.Intercept {
		if err := in.check(); err != nil {
			return sc, fmt.Errorf("intercept %d: %w", i+1, err)
		}
	}
	for i, ex := range sc.ExpectRequests {
		if err := ex.check(); err != nil {
			return sc, fmt.Errorf("expect_requests %d: %w", i+1, err)
		}
	}
	return sc, nil
}

const maxDelayMS = 60000

func (in Intercept) check() error {
	if err := in.RequestMatch.check(); err != nil {
		return err
	}
	if in.DelayMS == 0 && in.Status == 0 {
		return errors.New("give delay_ms, status, or both")
	}
	if in.DelayMS < 0 || in.DelayMS > maxDelayMS {
		return fmt.Errorf("delay_ms %d is outside 1-%d", in.DelayMS, maxDelayMS)
	}
	if in.Status != 0 && (in.Status < 200 || in.Status > 599) {
		return fmt.Errorf("status %d is outside 200-599", in.Status)
	}
	if in.Body != nil && in.Status == 0 {
		return errors.New("body needs a status to answer with")
	}
	return nil
}

func (ex ExpectRequest) check() error {
	if err := ex.RequestMatch.check(); err != nil {
		return err
	}
	if ex.Count == nil || *ex.Count < 0 {
		return errors.New("needs a count of 0 or more")
	}
	return nil
}

var methods = map[string]bool{"GET": true, "HEAD": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "OPTIONS": true}

func (m RequestMatch) check() error {
	if m.Method != "" && !methods[m.Method] {
		return fmt.Errorf("method %q isn't one of GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS", m.Method)
	}
	if !strings.HasPrefix(m.Path, "/") {
		return fmt.Errorf("path %q must start with /, like /api/trips or /_serverFn/*", m.Path)
	}
	if _, err := path.Match(m.Path, "/"); err != nil {
		return fmt.Errorf("path %q: %w", m.Path, err)
	}
	return nil
}

func (m RequestMatch) String() string {
	s := m.Path
	if m.Method != "" {
		s = m.Method + " " + s
	}
	if m.Contains != "" {
		s += fmt.Sprintf(" contains %q", m.Contains)
	}
	return s
}

func (s Step) check(shots map[string]bool) error {
	set := 0
	for _, isSet := range []bool{s.Goto != nil, s.Fill != nil, s.Click != nil, s.WaitFor != nil, s.Screenshot != nil} {
		if isSet {
			set++
		}
	}
	if set != 1 {
		return fmt.Errorf("has %d actions; each step has exactly one of goto, fill, click, wait_for, screenshot", set)
	}
	switch {
	case s.Goto != nil:
		return checkPath(*s.Goto)
	case s.Fill != nil:
		if s.Fill.Value == nil || *s.Fill.Value == "" {
			return errors.New("fill needs a non-empty value")
		}
		return s.Fill.Element.check()
	case s.Click != nil:
		if s.Click.Clicks < 0 || s.Click.Clicks > 3 {
			return fmt.Errorf("clicks %d is outside 1-3", s.Click.Clicks)
		}
		return s.Click.Element.check()
	case s.WaitFor != nil:
		return s.WaitFor.check()
	default:
		name := *s.Screenshot
		if !screenshotName.MatchString(name) {
			return fmt.Errorf("screenshot name %q must be letters, digits, - and _", name)
		}
		if shots[name] {
			return fmt.Errorf("screenshot name %q is already used (final is taken by the end-of-run screenshot)", name)
		}
		shots[name] = true
		return nil
	}
}

// checkPath accepts a path on the dev server, like /trips/new?draft=1. Never a
// full URL: every page comes from the server given with --url.
func checkPath(p string) error {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return fmt.Errorf("goto %q must be a path starting with a single /, like /trips/new", p)
	}
	return nil
}

func (e Element) check() error {
	set := 0
	for _, v := range []string{e.Selector, e.Label, e.Text} {
		if v != "" {
			set++
		}
	}
	if set != 1 {
		return errors.New("give exactly one of selector, label, text")
	}
	if e.TimeoutMS < 0 {
		return errors.New("timeout_ms can't be negative")
	}
	return nil
}

func (e Element) String() string {
	switch {
	case e.Selector != "":
		return fmt.Sprintf("selector=%q", e.Selector)
	case e.Label != "":
		return fmt.Sprintf("label=%q", e.Label)
	default:
		return fmt.Sprintf("text=%q", e.Text)
	}
}

func (w WaitFor) check() error {
	if (w.Path == "") == (w.Text == "") {
		return errors.New("wait_for needs exactly one of path, text")
	}
	if w.TimeoutMS < 0 {
		return errors.New("timeout_ms can't be negative")
	}
	if w.Path != "" {
		if !strings.HasPrefix(w.Path, "/") {
			return fmt.Errorf("wait_for path %q must start with /", w.Path)
		}
		if _, err := path.Match(w.Path, "/"); err != nil {
			return fmt.Errorf("wait_for path %q: %w", w.Path, err)
		}
	}
	return nil
}

func (s Step) String() string {
	switch {
	case s.Goto != nil:
		return "goto " + *s.Goto
	case s.Fill != nil:
		return "fill " + s.Fill.Element.String()
	case s.Click != nil && s.Click.Clicks > 1:
		return fmt.Sprintf("click %s x%d", s.Click.Element, s.Click.Clicks)
	case s.Click != nil:
		return "click " + s.Click.Element.String()
	case s.WaitFor != nil && s.WaitFor.Path != "":
		return "wait_for path=" + s.WaitFor.Path
	case s.WaitFor != nil:
		return fmt.Sprintf("wait_for text=%q", s.WaitFor.Text)
	default:
		return "screenshot " + *s.Screenshot
	}
}

// CheckServerURL accepts only the local dev server's URL (http on localhost,
// 127.0.0.1 or ::1) and returns its origin, like http://localhost:5173.
func CheckServerURL(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("pass --url with the URL that devserver.sh start printed")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("can't read the URL %q: %w", raw, err)
	}
	switch {
	case u.Scheme != "http":
		return "", fmt.Errorf("the URL %q must start with http://", raw)
	case u.User != nil:
		return "", fmt.Errorf("the URL %q must not contain a user or password", raw)
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return "", fmt.Errorf("the URL %q isn't local: browse only checks the dev server on localhost, 127.0.0.1 or [::1]", raw)
	}
	return "http://" + u.Host, nil
}
