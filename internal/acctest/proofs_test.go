package acctest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestWaitFor: a try that works ends the wait at once; one that keeps failing ends it after the
// timeout with its last error.
func TestWaitFor(t *testing.T) {
	tries := 0
	if err := WaitFor(t.Context(), "works", time.Minute, func(context.Context) error { tries++; return nil }); err != nil || tries != 1 {
		t.Fatalf("WaitFor = %v after %d tries, want nil after 1", err, tries)
	}
	failure := errors.New("still closed")
	start := time.Now()
	err := WaitFor(t.Context(), "open port", 50*time.Millisecond, func(context.Context) error { return failure })
	if !errors.Is(err, failure) || !strings.HasPrefix(err.Error(), "open port: not after 50ms: ") {
		t.Fatalf("WaitFor = %v, want the last error after the timeout", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("WaitFor waited %s, not the timeout", time.Since(start))
	}
}

// TestServerHost: the host of the endpoint; localhost is the IPv4 loopback address.
func TestServerHost(t *testing.T) {
	for endpoint, want := range map[string]string{
		"http://localhost:8000/api/v1":              "127.0.0.1",
		"https://coolify.example.com/api/v1":        "coolify.example.com",
		"http://[2001:db8::1]:8000/api/v1":          "2001:db8::1",
		"http://192.0.2.10:8000/api/v1?x=localhost": "192.0.2.10",
	} {
		t.Setenv("COOLIFY_ENDPOINT", endpoint)
		if got := ServerHost(t); got != want {
			t.Errorf("ServerHost(%s) = %q, want %q", endpoint, got, want)
		}
	}
}
