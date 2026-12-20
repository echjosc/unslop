package browse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

const (
	defaultStepTimeout = 10 * time.Second
	navigateTimeout    = 30 * time.Second
	captureTimeout     = 15 * time.Second
	quietWindow        = 500 * time.Millisecond
	quietLimit         = 10 * time.Second
)

// page runs steps in one tab of a Chrome that runs only this viewport.
type page struct {
	ctx      context.Context
	origin   string
	vp       Viewport
	dir      string
	res      *ViewportResult
	checks   map[string]int // check+path -> index in res.Checks
	traffic  *traffic
	readyDoc float64           // performance.timeOrigin of the document waitUntilReady last waited for
	vars     map[string]string // variables set by read steps, by name
}

func runViewport(browserCtx context.Context, origin string, vp Viewport, sc Scenario, dir string) ViewportResult {
	res := ViewportResult{
		Name: vp.Name, Width: vp.Width, Height: vp.Height, Mobile: vp.Mobile,
		Steps: []StepResult{}, Checks: []CheckResult{}, Console: []ConsoleEntry{}, Requests: []RequestEntry{}, Files: map[string]string{},
	}
	ctx, cancel := chromedp.NewContext(browserCtx, chromedp.WithNewBrowserContext())
	defer cancel()
	emulate := []chromedp.EmulateViewportOption{chromedp.EmulateScale(vp.Scale)}
	if vp.Mobile {
		emulate = append(emulate, chromedp.EmulateMobile, chromedp.EmulateTouch)
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(vp.Width, vp.Height, emulate...)); err != nil {
		res.Errors = append(res.Errors, "setting the viewport failed: "+err.Error())
		return res
	}
	console := collectConsole(ctx)
	traffic, err := watchTraffic(ctx, origin, sc.Intercept)
	if err != nil {
		res.Errors = append(res.Errors, "watching the requests failed: "+err.Error())
		return res
	}

	p := &page{ctx: ctx, origin: origin, vp: vp, dir: dir, res: &res, checks: map[string]int{}, traffic: traffic, vars: map[string]string{}}
	for i, step := range sc.Steps {
		start := time.Now()
		r := StepResult{N: i + 1, Step: step.String()}
		err := p.run(step.substitute(p.vars), &r)
		r.MS = time.Since(start).Milliseconds()
		r.OK = err == nil
		if err != nil {
			r.Error = err.Error()
		}
		res.Steps = append(res.Steps, r)
		if err != nil {
			break // later steps depend on this one
		}
	}
	p.captureFinal()

	traffic.settle(ctx)
	entries, err := console.finish(ctx)
	if err != nil {
		p.fail("reading the console: %v", err)
	}
	res.Console = entries
	checks, requests, errs := traffic.results(sc.ExpectRequests)
	res.Checks = append(res.Checks, checks...)
	res.Requests = requests
	res.Errors = append(res.Errors, errs...)
	return res
}

func (p *page) run(step Step, r *StepResult) error {
	switch {
	case step.Goto != nil:
		ctx, cancel := context.WithTimeout(p.ctx, navigateTimeout)
		defer cancel()
		target, err := gotoURL(p.origin, *step.Goto)
		if err != nil {
			return err
		}
		resp, err := chromedp.Run(ctx, chromedp.NavigateResponse(target))
		if err != nil {
			return err
		}
		if !strings.HasPrefix(*step.Goto, "/") {
			r.Note = "opened " + target
		}
		r.Status = resp.Status
		if err := p.waitUntilReady(r); err != nil {
			return err
		}
		p.checkPhone()
		return nil
	case step.Fill != nil:
		if err := p.waitUntilReady(r); err != nil {
			return err
		}
		return p.fill(*step.Fill)
	case step.Click != nil:
		if err := p.waitUntilReady(r); err != nil {
			return err
		}
		return p.click(*step.Click)
	case step.Expect != nil:
		if err := p.waitUntilReady(r); err != nil {
			return err
		}
		return p.expect(*step.Expect)
	case step.Read != nil:
		if err := p.waitUntilReady(r); err != nil {
			return err
		}
		value, err := p.read(*step.Read)
		if err != nil {
			return err
		}
		p.vars[step.Read.Into] = value
		r.Note = fmt.Sprintf("%s = %q", step.Read.Into, value)
		return nil
	case step.WaitFor != nil:
		if err := p.waitFor(*step.WaitFor); err != nil {
			return err
		}
		p.checkPhone()
		return nil
	default:
		name := *step.Screenshot + ".png"
		if err := p.screenshot(name); err != nil {
			return err
		}
		r.File = name
		return nil
	}
}

// waitUntilReady waits, once for each document the tab loads, until the
// page's own code has had its chance to run: no request in flight for
// quietWindow, then an idle main thread. A server-rendered page only works
// once its JavaScript takes over (hydrates); until then a click can submit a
// form natively and a filled value can be reset. It knows no framework: code
// that arrives late is a request, and code that runs is main-thread work.
// A page that never goes quiet, like one that keeps a long poll open, gets a
// note on the step after quietLimit, and the step runs anyway.
func (p *page) waitUntilReady(r *StepResult) error {
	doc, err := p.document()
	if err != nil || doc == p.readyDoc {
		return err
	}
	if open, ok := p.traffic.waitQuiet(p.ctx, quietWindow, quietLimit); !ok {
		r.Note = fmt.Sprintf("the network didn't go quiet within %s (%d requests in flight), so the step ran without waiting longer", quietLimit, open)
	}
	ctx, cancel := context.WithTimeout(p.ctx, captureTimeout)
	defer cancel()
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](idleScript, chromedp.EvalAwaitPromise)); err != nil {
		return fmt.Errorf("waiting for the page to be idle: %w", err)
	}
	p.readyDoc, err = p.document()
	return err
}

// document identifies the tab's current document: performance.timeOrigin
// is when it started loading, and changes only when another document loads.
func (p *page) document() (float64, error) {
	var doc float64
	err := poll(p.ctx, defaultStepTimeout, func(ctx context.Context) error {
		var err error
		doc, err = chromedp.Run(ctx, chromedp.Evaluate[float64]("performance.timeOrigin"))
		return err
	})
	return doc, err
}

func timeout(ms int) time.Duration {
	if ms == 0 {
		return defaultStepTimeout
	}
	return time.Duration(ms) * time.Millisecond
}

// found is what findScript returns: ok, or why not yet (wait), or why never
// (error), and where the element is.
type found struct {
	OK     bool    `json:"ok"`
	Wait   string  `json:"wait"`
	Error  string  `json:"error"`
	Name   string  `json:"name"`
	Sets   bool    `json:"sets"`  // fill sets the value instead of typing it
	Value  string  `json:"value"` // what a read step read
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// find waits for the element and prepares it for the action: for "fill" it
// focuses the field and selects its content; for "click" it scrolls the
// element into view and returns its center, once nothing covers it. Either
// way the element must be enabled, and in the same place on two polls in a
// row, so a step doesn't act on something still moving or about to be
// re-rendered.
func (p *page) find(el Element, action string) (found, error) {
	var f, last found
	err := poll(p.ctx, timeout(el.TimeoutMS), func(ctx context.Context) error {
		var err error
		f, err = chromedp.Run(ctx, chromedp.Evaluate[found](call(findScript, el, action)))
		switch {
		case err != nil:
			return err
		case f.Error != "":
			return &finalError{fmt.Errorf("%s", f.Error)}
		case !f.OK:
			last = found{}
			return fmt.Errorf("%s", f.Wait)
		case f != last:
			last = f
			return fmt.Errorf("%s is still moving", f.Name)
		}
		return nil
	})
	return f, err
}

// fill types the value into a text field, or sets it on a <select> or a date
// or time input, where typing does nothing. Either way the step fails unless
// the field holds the value afterwards.
func (p *page) fill(f Fill) error {
	el, err := p.find(f.Element, "fill")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(p.ctx, defaultStepTimeout)
	defer cancel()
	if el.Sets {
		problem, err := chromedp.Run(ctx, chromedp.Evaluate[string](call(setValueScript, f.Element, *f.Value)))
		if err != nil {
			return err
		}
		if problem != "" {
			return errors.New(problem)
		}
	} else if _, err := chromedp.Call(ctx, input.InsertText, input.InsertTextParams{Text: *f.Value}); err != nil {
		return err
	}
	problem, err := chromedp.Run(ctx, chromedp.Evaluate[string](call(filledScript, f.Element, *f.Value), chromedp.EvalAwaitPromise))
	if err != nil {
		return err
	}
	if problem != "" {
		return errors.New(problem)
	}
	return nil
}

func (p *page) click(c Click) error {
	f, err := p.find(c.Element, "click")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(p.ctx, defaultStepTimeout)
	defer cancel()
	for range max(c.Clicks, 1) {
		click := chromedp.MouseClickXY(f.X, f.Y)
		if p.vp.Mobile {
			click = chromedp.TapXY(f.X, f.Y)
		}
		if err := chromedp.Do(ctx, click); err != nil {
			return err
		}
	}
	return nil
}

func (p *page) waitFor(w WaitFor) error {
	return poll(p.ctx, timeout(w.TimeoutMS), func(ctx context.Context) error {
		if w.Path != "" {
			at, err := chromedp.Run(ctx, chromedp.Evaluate[string]("location.pathname"))
			if err != nil {
				return err
			}
			if ok, _ := path.Match(w.Path, at); !ok { // the pattern was checked when the scenario was read
				return fmt.Errorf("the page is at %s", at)
			}
			return nil
		}
		shows, err := chromedp.Run(ctx, chromedp.Evaluate[bool](call(showsTextScript, w.Text)))
		if err != nil {
			return err
		}
		if !shows {
			return fmt.Errorf("the page doesn't show %q", w.Text)
		}
		return nil
	})
}

// expect waits until the element passes the check. If it never does, the
// error says what was found instead: nothing, an element that's still there,
// another attribute value, other text, another size.
func (p *page) expect(e Expect) error {
	return poll(p.ctx, timeout(e.TimeoutMS), func(ctx context.Context) error {
		f, err := chromedp.Run(ctx, chromedp.Evaluate[found](call(expectScript, e.Element, e, sizeTolerance)))
		switch {
		case err != nil:
			return err
		case f.Error != "":
			return &finalError{errors.New(f.Error)}
		case !f.OK:
			return errors.New(f.Wait)
		}
		return nil
	})
}

// read waits for the element and returns its non-empty value, text or
// attribute.
func (p *page) read(rd Read) (string, error) {
	var value string
	err := poll(p.ctx, timeout(rd.TimeoutMS), func(ctx context.Context) error {
		f, err := chromedp.Run(ctx, chromedp.Evaluate[found](call(readScript, rd.Element, rd.Attribute)))
		switch {
		case err != nil:
			return err
		case f.Error != "":
			return &finalError{errors.New(f.Error)}
		case !f.OK:
			return errors.New(f.Wait)
		}
		value = f.Value
		return nil
	})
	return value, err
}

func (p *page) screenshot(name string) error {
	ctx, cancel := context.WithTimeout(p.ctx, captureTimeout)
	defer cancel()
	png, err := chromedp.Run(ctx, chromedp.FullScreenshot(100)) // quality 100 is PNG
	if err != nil {
		return err
	}
	return p.res.writeEvidence(p.dir, name, png)
}

// captureFinal saves the page text and a final screenshot, and runs the phone
// checks once more, whether or not the steps passed.
func (p *page) captureFinal() {
	ctx, cancel := context.WithTimeout(p.ctx, captureTimeout)
	defer cancel()
	if loc, err := chromedp.Run(ctx, chromedp.Location()); err != nil {
		p.fail("reading the final URL: %v", err)
	} else {
		p.res.FinalURL = loc
	}
	if text, err := chromedp.Run(ctx, chromedp.Evaluate[string](`document.body ? document.body.innerText : ""`)); err != nil {
		p.fail("reading the page text: %v", err)
	} else if err := p.res.writeEvidence(p.dir, "page.txt", []byte(text)); err != nil {
		p.fail("saving the page text: %v", err)
	}
	if err := p.screenshot("final.png"); err != nil {
		p.fail("taking the final screenshot: %v", err)
	}
	p.checkPhone()
}

func (p *page) fail(format string, args ...any) {
	p.res.Errors = append(p.res.Errors, fmt.Sprintf(format, args...))
}

// layout is what layoutScript returns.
type layout struct {
	Path        string  `json:"path"`
	HasMeta     bool    `json:"hasMeta"`
	Meta        string  `json:"meta"`
	DeviceWidth bool    `json:"deviceWidth"`
	ScrollWidth float64 `json:"scrollWidth"`
	Viewport    float64 `json:"viewport"`
	Widest      string  `json:"widest"`
	WidestWidth float64 `json:"widestWidth"`
	WidestRight float64 `json:"widestRight"`
}

// checkPhone checks, at phone width only, that the page has a viewport meta
// tag with width=device-width and doesn't scroll sideways. Each check is
// recorded once per page path; a later failure on the same path replaces a pass.
func (p *page) checkPhone() {
	if !p.vp.Mobile {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, captureTimeout)
	defer cancel()
	l, err := chromedp.Run(ctx, chromedp.Evaluate[layout](layoutScript))
	if err != nil {
		p.fail("running the phone checks: %v", err)
		return
	}
	meta := CheckResult{Check: "viewport-meta", Path: l.Path, OK: l.DeviceWidth}
	switch {
	case !l.HasMeta:
		meta.Detail = `no <meta name="viewport">, so phones lay the page out 980px wide and shrink it. Add <meta name="viewport" content="width=device-width, initial-scale=1">`
	case !l.DeviceWidth:
		meta.Detail = fmt.Sprintf(`<meta name="viewport" content=%q> has no width=device-width`, l.Meta)
	}
	p.record(meta)

	scroll := CheckResult{Check: "no-sideways-scroll", Path: l.Path, OK: l.ScrollWidth <= l.Viewport}
	if !scroll.OK {
		scroll.Detail = fmt.Sprintf("the page is %.0fpx wide in a %.0fpx viewport", l.ScrollWidth, l.Viewport)
		if l.Widest != "" {
			scroll.Detail += fmt.Sprintf("; widest overflowing element: %s (%.0fpx wide, right edge at %.0fpx)", l.Widest, l.WidestWidth, l.WidestRight)
		} else {
			scroll.Detail += "; no single element sticks out (look for negative margins or transforms)"
		}
	}
	p.record(scroll)
}

func (p *page) record(c CheckResult) {
	key := c.Check + "\x00" + c.Path
	i, seen := p.checks[key]
	switch {
	case !seen:
		p.checks[key] = len(p.res.Checks)
		p.res.Checks = append(p.res.Checks, c)
	case p.res.Checks[i].OK && !c.OK:
		p.res.Checks[i] = c
	}
}

// consoleLog records console errors and uncaught exceptions in a tab.
type consoleLog struct {
	marker string
	cancel context.CancelFunc
	done   chan []ConsoleEntry
}

func collectConsole(ctx context.Context) *consoleLog {
	ctx, cancel := context.WithCancel(ctx)
	c := &consoleLog{marker: fmt.Sprintf("unslop-browse-end-%d", time.Now().UnixNano()), cancel: cancel, done: make(chan []ConsoleEntry, 1)}
	messages := chromedp.Console(ctx)
	go func() {
		entries := []ConsoleEntry{}
		for m, err := range messages {
			if err != nil {
				break // the stream ends with the context's error when it's canceled
			}
			if m.Type == chromedp.ConsoleDebug && m.Text == c.marker {
				break
			}
			if m.Type != chromedp.ConsoleError && !m.IsException() {
				continue
			}
			e := ConsoleEntry{Type: string(m.Type), Text: m.Text, URL: m.URL}
			if m.URL != "" {
				e.Line, e.Column = m.Line+1, m.Column+1
			}
			entries = append(entries, e)
		}
		c.done <- entries
	}()
	return c
}

// finish writes the end marker to the console and returns the messages that
// came before it. Canceling the stream instead would drop the messages still
// on their way, like the error for a 404 that answered just before the end.
func (c *consoleLog) finish(ctx context.Context) ([]ConsoleEntry, error) {
	defer c.cancel()
	ctx, cancel := context.WithTimeout(ctx, captureTimeout)
	defer cancel()
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](call(`function (m) { console.debug(m); return true; }`, c.marker))); err != nil {
		c.cancel()
		return <-c.done, fmt.Errorf("writing the end marker: %w", err)
	}
	select {
	case entries := <-c.done:
		return entries, nil
	case <-ctx.Done():
		c.cancel()
		return <-c.done, fmt.Errorf("the end marker didn't arrive within %s", captureTimeout)
	}
}

// call builds a call of a JavaScript function with JSON-encoded arguments, so
// values from the scenario reach the page only as data.
func call(fn string, args ...any) string {
	s := "(" + fn + ")("
	for i, a := range args {
		b, err := json.Marshal(a)
		if err != nil {
			panic(err) // strings and Element always encode
		}
		if i > 0 {
			s += ", "
		}
		s += string(b)
	}
	return s + ")"
}

const describeJS = `const describe = (el) => {
  let s = el.tagName.toLowerCase();
  if (el.id) s += "#" + el.id;
  for (const c of Array.from(el.classList).slice(0, 3)) s += "." + c;
  return s;
};`

// locateJS defines locate(loc): the first visible element the locator
// matches, or why there's none yet (wait) or never will be (error).
const locateJS = describeJS + `
const norm = (s) => (s || "").replace(/\s+/g, " ").trim();
const locate = (loc) => {
  const visible = (el) => {
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden";
  };
  let candidates = [];
  if (loc.selector) {
    try {
      candidates = Array.from(document.querySelectorAll(loc.selector));
    } catch (e) {
      return { error: "invalid CSS selector " + JSON.stringify(loc.selector) + ": " + e.message };
    }
  } else if (loc.label) {
    for (const l of document.querySelectorAll("label")) {
      if (l.control && norm(l.textContent) === loc.label) candidates.push(l.control);
    }
    for (const el of document.querySelectorAll("[aria-label]")) {
      if (norm(el.getAttribute("aria-label")) === loc.label) candidates.push(el);
    }
  } else {
    const clickable = "button, a, [role=button], [role=link], input[type=submit], input[type=button], summary";
    for (const el of document.querySelectorAll(clickable)) {
      if (norm(el.innerText || el.value) === loc.text) candidates.push(el);
    }
  }
  const el = candidates.find(visible);
  if (!el) {
    return { wait: candidates.length ? candidates.length + " match, but none is visible" : "nothing matches" };
  }
  return { el };
};
// Typing into these does nothing in Chrome, so fill sets their value instead.
const setInputFormats = {
  date: "yyyy-mm-dd, like 2027-06-01",
  time: "hh:mm, like 09:30",
  "datetime-local": "yyyy-mm-ddThh:mm, like 2027-06-01T09:30",
  month: "yyyy-mm, like 2027-06",
  week: "yyyy-Www, like 2027-W22",
};
const setsValue = (el) => el.tagName === "SELECT" || (el.tagName === "INPUT" && el.type in setInputFormats);`

const findScript = `function (loc, action) {
  ` + locateJS + `
  const located = locate(loc);
  if (!located.el) return located;
  const el = located.el;
  if (el.matches(":disabled") || el.getAttribute("aria-disabled") === "true") return { wait: describe(el) + " is disabled" };
  el.scrollIntoView({ block: "center", inline: "center" });
  let sets = false;
  if (action === "fill") {
    if (el.tagName === "SELECT" && el.multiple) return { error: describe(el) + " is a <select multiple>; fill picks one option" };
    if (el.readOnly) return { wait: describe(el) + " is read-only" };
    sets = setsValue(el);
    el.focus();
    if (!sets && typeof el.select === "function") {
      el.select();
    } else if (!sets) {
      const range = document.createRange();
      range.selectNodeContents(el);
      getSelection().removeAllRanges();
      getSelection().addRange(range);
    }
    if (document.activeElement !== el) return { wait: describe(el) + " can't take focus" };
  }
  const r = el.getBoundingClientRect();
  const x = r.left + r.width / 2;
  const y = r.top + r.height / 2;
  if (action === "click") {
    const hit = document.elementFromPoint(x, y);
    if (hit !== el && !el.contains(hit)) {
      return { wait: describe(el) + " is covered by " + (hit ? describe(hit) : "nothing") };
    }
  }
  return { ok: true, name: describe(el), sets, x, y, width: r.width, height: r.height };
}`

// setValueScript sets a <select> (by an option's value or text) or a date or
// time input the way the browser does when a user picks a value: through the
// element's own value setter, which a framework's wrapper can't intercept,
// then a bubbling input and change event, so the framework's handlers see it.
const setValueScript = `function (loc, value) {
  ` + locateJS + `
  const located = locate(loc);
  if (!located.el) return located.error || located.wait;
  const el = located.el;
  let v = value;
  if (el.tagName === "SELECT") {
    const options = Array.from(el.options);
    const option = options.find((o) => o.value === value) || options.find((o) => norm(o.text) === value);
    if (!option) {
      return describe(el) + " has no option with the value or text " + JSON.stringify(value) +
        "; its options are " + options.map((o) => JSON.stringify(o.value) + " (" + norm(o.text) + ")").join(", ");
    }
    v = option.value;
  }
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value").set.call(el, v);
  el.dispatchEvent(new Event("input", { bubbles: true }));
  el.dispatchEvent(new Event("change", { bubbles: true }));
  return "";
}`

// filledScript checks, after a pause for the framework to render, that the
// filled element holds the value: a controlled field whose handler rejected
// it, or a value in the wrong format, leaves something else there.
const filledScript = `async function (loc, value) {
  ` + locateJS + `
  await new Promise((resolve) => setTimeout(resolve, 100));
  const located = locate(loc);
  if (!located.el) return "after the fill, " + (located.error || located.wait);
  const el = located.el;
  if (el.tagName === "SELECT") {
    const option = el.selectedOptions[0];
    if (option && (option.value === value || norm(option.text) === value)) return "";
    return describe(el) + " shows " + (option ? JSON.stringify(norm(option.text)) : "no option") + " after the fill, not " + JSON.stringify(value);
  }
  const editable = el.tagName === "INPUT" || el.tagName === "TEXTAREA";
  const shows = editable ? el.value : el.innerText;
  if (editable ? shows === value : norm(shows) === norm(value)) return "";
  let msg = describe(el) + " shows " + JSON.stringify(shows) + " after the fill, not " + JSON.stringify(value);
  if (el.tagName === "INPUT" && el.type in setInputFormats) {
    msg += "; an <input type=" + el.type + "> takes its value as " + setInputFormats[el.type];
  }
  return msg;
}`

// expectScript checks one expectation; when it fails, wait says what the
// page has instead. An element that matches but isn't visible counts as absent.
const expectScript = `function (loc, exp, tolerance) {
  ` + locateJS + `
  const located = locate(loc);
  if (located.error) return located;
  if (exp.absent) {
    return located.el ? { wait: describe(located.el) + " is there and visible" } : { ok: true };
  }
  if (!located.el) return located;
  const el = located.el;
  const name = describe(el);
  if (exp.attribute) {
    const want = exp.attribute.value;
    const got = el.getAttribute(exp.attribute.name);
    if (got === want) return { ok: true };
    if (got === null) return { wait: name + " has no " + exp.attribute.name + " attribute, want " + JSON.stringify(want) };
    return { wait: name + " has " + exp.attribute.name + "=" + JSON.stringify(got) + ", not " + JSON.stringify(want) };
  }
  if (exp.contains !== null) {
    const text = norm(el.innerText);
    if (text.includes(norm(exp.contains))) return { ok: true };
    const shown = text.length > 300 ? text.slice(0, 300) + "..." : text;
    return { wait: name + " shows " + JSON.stringify(shown) + ", which doesn't contain " + JSON.stringify(exp.contains) };
  }
  if (exp.width !== null || exp.height !== null) {
    const r = el.getBoundingClientRect();
    const off = (got, want) => want !== null && Math.abs(got - want) > tolerance;
    if (!off(r.width, exp.width) && !off(r.height, exp.height)) return { ok: true };
    const px = (n) => Math.round(n * 10) / 10 + "px";
    const want = [];
    if (exp.width !== null) want.push("width " + px(exp.width));
    if (exp.height !== null) want.push("height " + px(exp.height));
    return { wait: name + " is " + px(r.width) + " wide and " + px(r.height) + " high, want " + want.join(" and ") + " (within " + tolerance + "px)" };
  }
  return { ok: true };
}`

// readScript reads a field's value, an element's text, or an attribute. An
// empty value isn't read yet: a field filled in by the page's script is
// often empty at first.
const readScript = `function (loc, attribute) {
  ` + locateJS + `
  const located = locate(loc);
  if (!located.el) return located;
  const el = located.el;
  let value;
  if (attribute) {
    value = el.getAttribute(attribute);
    if (value === null) return { wait: describe(el) + " has no " + attribute + " attribute" };
  } else if (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.tagName === "SELECT") {
    value = el.value;
  } else {
    value = norm(el.innerText);
  }
  if (value === "") return { wait: describe(el) + " is empty" };
  return { ok: true, value };
}`

const idleScript = `new Promise((resolve) => requestIdleCallback(() => resolve(true), { timeout: 2000 }))`

const showsTextScript = `function (text) {
  return document.body !== null && document.body.innerText.includes(text);
}`

// layoutScript measures what the phone checks need. An element inside a
// container that clips or scrolls sideways doesn't make the page scroll, so
// it's never named.
const layoutScript = `(() => {
  ` + describeJS + `
  const meta = document.querySelector('meta[name="viewport"]');
  const content = meta ? meta.getAttribute("content") || "" : "";
  const de = document.documentElement;
  const out = {
    path: location.pathname,
    hasMeta: meta !== null,
    meta: content,
    deviceWidth: /(^|[\s,])width\s*=\s*device-width/.test(content),
    scrollWidth: de.scrollWidth,
    viewport: de.clientWidth,
    widest: "", widestWidth: 0, widestRight: 0,
  };
  if (de.scrollWidth <= de.clientWidth || !document.body) return out;
  const clipped = (el) => {
    for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
      if (getComputedStyle(p).overflowX !== "visible") return true;
    }
    return false;
  };
  for (const el of document.body.querySelectorAll("*")) {
    const r = el.getBoundingClientRect();
    const left = r.left + scrollX;
    const right = r.right + scrollX;
    if (r.width === 0 || (right <= out.viewport + 0.5 && left >= -0.5) || clipped(el)) continue;
    if (r.width > out.widestWidth) {
      out.widest = describe(el);
      out.widestWidth = r.width;
      out.widestRight = right;
    }
  }
  return out;
})()`
