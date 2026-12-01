package emulator

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// OutsideUserAgent is the User-Agent of the client that plays "someone else" in the race tests (the
// Coolify UI, the API, a second Terraform run). Hooks do not count its requests, so a hook can change
// an object through the API without triggering itself.
const OutsideUserAgent = "terraform-provider-coolify/outside"

// Hooks runs test functions at exact points of the provider's request flow: before or after the
// n-th request with a method and path. The race tests use them to change or delete an object
// between a create or update and its read-back, or during a destroy. The emulator has its own
// (Emulator.Before, Emulator.After); acctest.RaceProxy puts them in front of a real Coolify.
//
// A Before function runs before the request reaches Coolify; an After function runs after Coolify
// answered and before the provider gets the answer. The request waits for the function, other
// requests do not. Requests of OutsideUserAgent are not counted. At the end of the test every hook
// must have run: a timing point that is never reached proves nothing.
type Hooks struct {
	t     testing.TB
	mu    sync.Mutex
	hooks []*hook
}

type hook struct {
	method string
	path   *regexp.Regexp
	nth    int
	after  bool
	fn     func(path string)
	seen   int
	fired  bool
}

// NewHooks returns hooks that report a hook that never ran when the test ends.
func NewHooks(t testing.TB) *Hooks {
	h := &Hooks{t: t}
	t.Cleanup(func() {
		if t.Skipped() || t.Failed() {
			return
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, k := range h.hooks {
			if !k.fired {
				t.Errorf("hook %s %s #%d never ran (%d matching requests)", k.method, k.path, k.nth, k.seen)
			}
		}
	})
	return h
}

// Before runs fn before the nth request (from 1, counted from now) whose method and API path
// (without /api/v1) match. pathPattern is a regular expression for the whole path, e.g.
// `/projects/[^/]+`; fn gets the path of the request.
func (h *Hooks) Before(method, pathPattern string, nth int, fn func(path string)) {
	h.add(method, pathPattern, nth, false, fn)
}

// After runs fn after Coolify answered the nth matching request and before the provider gets the
// answer.
func (h *Hooks) After(method, pathPattern string, nth int, fn func(path string)) {
	h.add(method, pathPattern, nth, true, fn)
}

func (h *Hooks) add(method, pathPattern string, nth int, after bool, fn func(path string)) {
	if nth < 1 {
		h.t.Fatalf("hook %s %s: nth must be 1 or more", method, pathPattern)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hooks = append(h.hooks, &hook{method: method, path: regexp.MustCompile("^(?:" + pathPattern + ")$"), nth: nth, after: after, fn: fn})
}

// take counts the request and returns the functions to run before and after it.
func (h *Hooks) take(r *http.Request) (before, after []func(string)) {
	if r.Header.Get("User-Agent") == OutsideUserAgent {
		return nil, nil
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, k := range h.hooks {
		if k.fired || k.method != r.Method || !k.path.MatchString(path) {
			continue
		}
		k.seen++
		if k.seen != k.nth {
			continue
		}
		k.fired = true
		if k.after {
			after = append(after, k.fn)
		} else {
			before = append(before, k.fn)
		}
	}
	return before, after
}

// Wrap returns next with the hooks around it.
func (h *Hooks) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		before, after := h.take(r)
		path := strings.TrimPrefix(r.URL.Path, "/api/v1")
		for _, fn := range before {
			fn(path)
		}
		if len(after) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		next.ServeHTTP(rec, r)
		for _, fn := range after {
			fn(path)
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = bytes.NewReader(rec.Body.Bytes()).WriteTo(w)
	})
}

// Hooks returns the emulator's hooks, to share test cases with acctest.RaceProxy.
func (f *Emulator) Hooks() *Hooks { return f.hooks }

// Before runs fn before the nth matching request (Hooks.Before).
func (f *Emulator) Before(method, pathPattern string, nth int, fn func(path string)) {
	f.hooks.Before(method, pathPattern, nth, fn)
}

// After runs fn after the nth matching request, before the provider gets the answer (Hooks.After).
func (f *Emulator) After(method, pathPattern string, nth int, fn func(path string)) {
	f.hooks.After(method, pathPattern, nth, fn)
}
