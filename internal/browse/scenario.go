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
	Viewports []Viewport `json:"viewports"`
	Steps     []Step     `json:"steps"`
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
	Click      *Element `json:"click"`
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
	return sc, nil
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
		return s.Click.check()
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
	case s.Click != nil:
		return "click " + s.Click.String()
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
