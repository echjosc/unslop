package browse

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

const (
	settleQuiet   = 300 * time.Millisecond
	settleTimeout = 5 * time.Second
)

// RequestEntry is a page load, fetch or XHR to the dev server, as run.json
// lists it. Decoded is the text of the base64 parts of its path and query,
// which is what a server function's encoded id says.
type RequestEntry struct {
	Type        string `json:"type"`
	Method      string `json:"method"`
	Path        string `json:"path"` // with the query
	Decoded     string `json:"decoded,omitempty"`
	Status      int64  `json:"status,omitempty"`
	Failed      string `json:"failed,omitempty"`
	Intercepted string `json:"intercepted,omitempty"`
}

var listedTypes = map[network.ResourceType]bool{
	network.ResourceTypeDocument: true,
	network.ResourceTypeFetch:    true,
	network.ResourceTypeXHR:      true,
}

type sentRequest struct {
	method string
	url    *url.URL
}

// traffic watches one tab's requests: it counts them for expect_requests,
// lists them for run.json, knows which are still in flight, and handles the
// intercepts.
type traffic struct {
	origin     string
	intercepts []Intercept

	mu         sync.Mutex
	sent       []sentRequest // every request to the dev server
	listed     []RequestEntry
	index      map[network.RequestID]int // request -> index in listed
	inFlight   map[network.RequestID]bool
	lastChange time.Time
	hits       []int                        // requests each intercept handled
	notes      map[network.RequestID]string // what an intercept did to a request
	errors     []string
}

// watchTraffic starts watching the tab's requests and, when the scenario has
// intercepts, pausing the dev server's requests so they can be handled.
func watchTraffic(ctx context.Context, origin string, intercepts []Intercept) (*traffic, error) {
	t := &traffic{
		origin:     origin,
		intercepts: intercepts,
		index:      map[network.RequestID]int{},
		inFlight:   map[network.RequestID]bool{},
		lastChange: time.Now(),
		hits:       make([]int, len(intercepts)),
		notes:      map[network.RequestID]string{},
	}
	if err := chromedp.Listen(ctx, t.onEvent); err != nil {
		return nil, err
	}
	if len(intercepts) == 0 {
		return t, nil
	}
	paused := chromedp.Events(ctx, fetch.RequestPaused)
	patterns := []*fetch.RequestPattern{{URLPattern: origin + "/*"}}
	if _, err := chromedp.Call(ctx, fetch.Enable, fetch.EnableParams{Patterns: patterns}); err != nil {
		return nil, fmt.Errorf("turning on request interception: %w", err)
	}
	go func() {
		for ev, err := range paused {
			if err != nil {
				return // the stream ends with the context's error when the tab closes
			}
			go t.handlePaused(ctx, ev)
		}
	}()
	return t, nil
}

// onEvent runs in the loop that reads the tab's messages, so it only records.
func (t *traffic) onEvent(ev any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch ev := ev.(type) {
	case *network.EventRequestWillBeSent:
		if ev.Type != network.ResourceTypeEventSource && ev.Type != network.ResourceTypeWebSocket {
			t.inFlight[ev.RequestID] = true
		}
		t.lastChange = time.Now()
		u, ok := t.onServer(ev.Request.URL)
		if !ok {
			return
		}
		t.sent = append(t.sent, sentRequest{method: ev.Request.Method, url: u})
		if listedTypes[ev.Type] {
			_, decoded := requestText(u)
			t.index[ev.RequestID] = len(t.listed)
			t.listed = append(t.listed, RequestEntry{Type: string(ev.Type), Method: ev.Request.Method, Path: u.RequestURI(), Decoded: decoded})
		}
	case *network.EventResponseReceived:
		if i, ok := t.index[ev.RequestID]; ok {
			t.listed[i].Status = ev.Response.Status
		}
	case *network.EventLoadingFinished:
		delete(t.inFlight, ev.RequestID)
		t.lastChange = time.Now()
	case *network.EventLoadingFailed:
		delete(t.inFlight, ev.RequestID)
		t.lastChange = time.Now()
		if i, ok := t.index[ev.RequestID]; ok {
			t.listed[i].Failed = ev.ErrorText
		}
	}
}

func (t *traffic) onServer(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme+"://"+u.Host != t.origin {
		return nil, false
	}
	return u, true
}

func (t *traffic) handlePaused(ctx context.Context, ev fetch.EventRequestPaused) {
	i := -1
	if u, ok := t.onServer(ev.Request.URL); ok {
		for j, in := range t.intercepts {
			if in.matches(ev.Request.Method, u) {
				i = j
				break
			}
		}
	}
	var err error
	if i < 0 {
		_, err = chromedp.Call(ctx, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: ev.RequestID})
	} else {
		err = t.intercept(ctx, ev, i)
	}
	if err != nil && ctx.Err() == nil {
		t.mu.Lock()
		t.errors = append(t.errors, fmt.Sprintf("handling the request %s %s: %v", ev.Request.Method, ev.Request.URL, err))
		t.mu.Unlock()
	}
}

func (t *traffic) intercept(ctx context.Context, ev fetch.EventRequestPaused, i int) error {
	in := t.intercepts[i]
	var did []string
	if in.DelayMS > 0 {
		did = append(did, fmt.Sprintf("delayed %dms", in.DelayMS))
	}
	if in.Status != 0 {
		did = append(did, fmt.Sprintf("answered %d", in.Status))
	}
	t.mu.Lock()
	t.hits[i]++
	t.notes[ev.NetworkID] = strings.Join(did, ", ") + " by intercept " + fmt.Sprint(i+1)
	t.mu.Unlock()

	if in.DelayMS > 0 {
		select {
		case <-time.After(time.Duration(in.DelayMS) * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if in.Status == 0 {
		_, err := chromedp.Call(ctx, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: ev.RequestID})
		return err
	}
	var body string
	if in.Body != nil {
		body = *in.Body
	}
	contentType := "text/plain; charset=utf-8"
	if json.Valid([]byte(body)) {
		contentType = "application/json"
	}
	_, err := chromedp.Call(ctx, fetch.FulfillRequest, fetch.FulfillRequestParams{
		RequestID:       ev.RequestID,
		ResponseCode:    int64(in.Status),
		ResponseHeaders: []*fetch.HeaderEntry{{Name: "Content-Type", Value: contentType}},
		Body:            []byte(body),
	})
	return err
}

// settle waits until no request has been in flight for settleQuiet, so a
// response that arrives late (and the console message it causes) is seen
// before the tab closes. A page that keeps a request open, like a long poll,
// ends the wait after settleTimeout.
func (t *traffic) settle(ctx context.Context) {
	t.waitQuiet(ctx, settleQuiet, settleTimeout)
}

// waitQuiet waits until no request has been in flight for quiet, for at most
// limit. When it gives up, ok is false and open is how many were in flight.
func (t *traffic) waitQuiet(ctx context.Context, quiet, limit time.Duration) (open int, ok bool) {
	deadline := time.Now().Add(limit)
	for {
		t.mu.Lock()
		open = len(t.inFlight)
		idle := open == 0 && time.Since(t.lastChange) >= quiet
		t.mu.Unlock()
		if idle {
			return 0, true
		}
		if !time.Now().Before(deadline) {
			return open, false
		}
		select {
		case <-ctx.Done():
			return open, false
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// results returns a check for each intercept (it must have matched a
// request, or the scenario tests nothing) and each expect_requests, the
// listed requests, and errors from handling requests.
func (t *traffic) results(expects []ExpectRequest) ([]CheckResult, []RequestEntry, []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var checks []CheckResult
	for i, in := range t.intercepts {
		c := CheckResult{Check: "intercept", Path: in.RequestMatch.String(), OK: t.hits[i] > 0, Detail: fmt.Sprintf("handled %d requests", t.hits[i])}
		if !c.OK {
			c.Detail = `matched no request; compare its method, path and contains with the "requests" in run.json`
		}
		checks = append(checks, c)
	}
	for _, ex := range expects {
		n := 0
		for _, r := range t.sent {
			if ex.matches(r.method, r.url) {
				n++
			}
		}
		c := CheckResult{Check: "expect_requests", Path: ex.RequestMatch.String(), OK: n == *ex.Count, Detail: fmt.Sprintf("%d matched, want %d", n, *ex.Count)}
		checks = append(checks, c)
	}
	requests := append([]RequestEntry{}, t.listed...)
	for id, i := range t.index {
		if note, ok := t.notes[id]; ok {
			requests[i].Intercepted = note
		}
	}
	return checks, requests, append([]string(nil), t.errors...)
}

func (m RequestMatch) matches(method string, u *url.URL) bool {
	if m.Method != "" && m.Method != method {
		return false
	}
	if ok, _ := path.Match(m.Path, u.Path); !ok { // the pattern was checked when the scenario was read
		return false
	}
	if m.Contains == "" {
		return true
	}
	plain, decoded := requestText(u)
	return strings.Contains(plain, m.Contains) || strings.Contains(decoded, m.Contains)
}

// requestText returns what Contains looks in: the path and query with
// percent-encoding decoded, and the decoded text of each path segment and
// query value that is base64 or base64url, joined by spaces.
func requestText(u *url.URL) (plain, decoded string) {
	plain = u.Path
	var parts []string
	for _, seg := range strings.Split(u.Path, "/") {
		if text, ok := base64Text(seg); ok {
			parts = append(parts, text)
		}
	}
	if u.RawQuery != "" {
		query, err := url.QueryUnescape(u.RawQuery)
		if err != nil {
			query = u.RawQuery
		}
		plain += "?" + query
		for _, pair := range strings.Split(u.RawQuery, "&") {
			_, value, _ := strings.Cut(pair, "=")
			if v, err := url.QueryUnescape(value); err == nil {
				if text, ok := base64Text(v); ok {
					parts = append(parts, text)
				}
			}
		}
	}
	return plain, strings.Join(parts, " ")
}

// base64Text decodes s when it's base64 of printable text. Short strings are
// skipped: plenty of ordinary words are valid base64 of nonsense.
func base64Text(s string) (string, bool) {
	if len(s) < 8 {
		return "", false
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		b, err := enc.DecodeString(s)
		if err != nil || !utf8.Valid(b) {
			continue
		}
		text := string(b)
		printable := true
		for _, r := range text {
			if !unicode.IsPrint(r) && !unicode.IsSpace(r) {
				printable = false
				break
			}
		}
		if printable {
			return text, true
		}
	}
	return "", false
}
