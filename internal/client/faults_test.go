package client

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Servers that break the rules of HTTP. Every request must end in time with an error of the
// client (never a panic or a hang), must not read without end, and must never follow a redirect:
// it would carry the token and the body to another host.

// faultToken is the token of the fault tests. No request may carry it outside the Authorization
// header, and no error may show it.
const faultToken = "9|FaultTestToken"

// rawServer is a server on a loopback port that speaks raw TCP. answer gets each connection after
// its request (head and body) was read, and the head as the client sent it. The connection closes
// when answer returns. done closes when the test ends, so an answer that waits returns then.
// connections counts the connections.
type rawServer struct {
	url         string
	done        chan struct{}
	connections atomic.Int32
}

func newRawServer(t *testing.T, answer func(conn net.Conn, head string, done <-chan struct{})) *rawServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &rawServer{url: "http://" + ln.Addr().String(), done: make(chan struct{})}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		close(s.done)
		_ = ln.Close()
		wg.Wait()
	})
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.connections.Add(1)
			wg.Go(func() {
				defer conn.Close()
				head, ok := readRequest(conn)
				if ok {
					answer(conn, head, s.done)
				}
			})
		}
	})
	return s
}

// readRequest reads one request and returns its head.
func readRequest(conn net.Conn) (string, bool) {
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	defer func() { _ = conn.SetReadDeadline(time.Time{}) }()
	r := bufio.NewReader(conn)
	var head strings.Builder
	length := 0
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return head.String(), false
		}
		if strings.TrimSpace(line) == "" {
			break
		}
		head.WriteString(line)
		if name, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(name, "content-length") {
			_, _ = fmt.Sscan(strings.TrimSpace(value), &length)
		}
	}
	_, err := io.ReadFull(r, make([]byte, length))
	return head.String(), err == nil
}

// write is an answer that writes parts and returns (the connection closes). A complete head
// gets "Connection: close", as a real server that closes says: without it the client sends its
// next request on the closed connection, and Go retries that only for GET and DELETE, so a POST
// or PATCH would fail with "connection reset by peer" (seen on Linux).
func write(parts ...string) func(net.Conn, string, <-chan struct{}) {
	if len(parts) > 0 && strings.HasPrefix(parts[0], "HTTP/") && strings.Contains(parts[0], "\r\n\r\n") &&
		!strings.Contains(strings.ToLower(parts[0]), "\r\nconnection:") {
		status, rest, _ := strings.Cut(parts[0], "\r\n")
		parts = append([]string{status + "\r\nConnection: close\r\n" + rest}, parts[1:]...)
	}
	return func(conn net.Conn, _ string, _ <-chan struct{}) {
		for _, p := range parts {
			if _, err := conn.Write([]byte(p)); err != nil {
				return
			}
		}
	}
}

func newFaultClient(t *testing.T, url string) *Client {
	t.Helper()
	c, err := New(Config{Endpoint: url + "/api/v1", Token: faultToken, UserAgent: "terraform-provider-coolify/test"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// within runs call and fails the test when it does not end in limit, or when its error shows the
// token. It returns the error of call.
func within(t *testing.T, limit time.Duration, call func() error) error {
	t.Helper()
	result := make(chan error, 1)
	start := time.Now()
	go func() { result <- call() }()
	select {
	case err := <-result:
		if err != nil && strings.Contains(err.Error(), "FaultTestToken") {
			t.Errorf("the error shows the token: %v", err)
		}
		t.Logf("after %v: %v", time.Since(start).Round(time.Millisecond), err)
		return err
	case <-time.After(limit):
		t.Fatalf("the request did not end in %v", limit)
		return nil
	}
}

// wantError fails the test unless err is an error that names the request and contains all of want.
func wantError(t *testing.T, err error, request string, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one with %q", want)
	}
	if !strings.HasPrefix(err.Error(), request+": ") {
		t.Errorf("error = %q, want it to start with %q", err, request+": ")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error = %q, want it to contain %q", err, w)
		}
	}
}

func createProject(c *Client) func() error {
	return func() error {
		_, err := c.CreateProject(context.Background(), CreateProjectRequest{Name: "x"})
		return err
	}
}

func listProjects(c *Client) func() error {
	return func() error {
		_, err := c.ListProjects(context.Background())
		return err
	}
}

// TestFaults_connectionsThatBreak: a connection that closes before or during the answer, or
// sends no HTTP, is an error at once.
func TestFaults_connectionsThatBreak(t *testing.T) {
	tests := []struct {
		name   string
		answer func(net.Conn, string, <-chan struct{})
		want   string
	}{
		{"closed after the request", write(), "EOF"},
		{"half a status line", write("HTTP/1.1 2"), "malformed HTTP"},
		{"bytes that are no HTTP", write("\x00\x9f\x92\x96\xff\r\n\r\n"), "malformed HTTP"},
		{"a body shorter than its length", write("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n[{\"uuid\":"), "unexpected EOF"},
		{"a chunked body that stops", write("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n10\r\n[{\"uuid\""), "unexpected EOF"},
		{"a head without end", func(conn net.Conn, _ string, _ <-chan struct{}) {
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nX-Long: "))
			line := []byte(strings.Repeat("a", 64<<10))
			for range 256 { // 16 MiB, more than Go's limit of 10 MiB for a head
				if _, err := conn.Write(line); err != nil {
					return
				}
			}
		}, "server response headers exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newFaultClient(t, newRawServer(t, tt.answer).url)
			wantError(t, within(t, 10*time.Second, listProjects(c)), "GET /projects", tt.want)
			// A change too: the provider can't know if it went through.
			wantError(t, within(t, 10*time.Second, createProject(c)), "POST /projects", tt.want)
		})
	}
}

// TestFaults_answersThatAreTooLarge: the client stops reading at maxResponseSize and reports it,
// so an answer without end does not fill the memory.
func TestFaults_answersThatAreTooLarge(t *testing.T) {
	old := maxResponseSize
	maxResponseSize = 1 << 20
	t.Cleanup(func() { maxResponseSize = old })
	megabyte := strings.Repeat("a", 1<<20)

	t.Run("a length over the limit", func(t *testing.T) {
		var sent atomic.Int32
		s := newRawServer(t, func(conn net.Conn, _ string, _ <-chan struct{}) {
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 67108864\r\n\r\n"))
			for range 64 {
				if _, err := conn.Write([]byte(megabyte)); err != nil {
					return
				}
				sent.Add(1)
			}
		})
		c := newFaultClient(t, s.url)
		wantError(t, within(t, 10*time.Second, listProjects(c)), "GET /projects", "larger than 1 MiB")
		if n := sent.Load(); n >= 16 {
			t.Errorf("the server sent %d MiB, want the client to stop reading", n)
		}
	})

	t.Run("chunks that never stop", func(t *testing.T) {
		var sent atomic.Int32
		s := newRawServer(t, func(conn net.Conn, _ string, done <-chan struct{}) {
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n"))
			for {
				if _, err := fmt.Fprintf(conn, "100000\r\n%s\r\n", megabyte); err != nil {
					return
				}
				sent.Add(1)
				select {
				case <-done:
					return
				default:
				}
			}
		})
		c := newFaultClient(t, s.url)
		wantError(t, within(t, 10*time.Second, listProjects(c)), "GET /projects", "larger than 1 MiB")
		time.Sleep(300 * time.Millisecond)
		if n := sent.Load(); n >= 16 {
			t.Errorf("the server sent %d MiB, want the client to stop reading", n)
		}
	})

	t.Run("an error with a long body", func(t *testing.T) {
		s := newRawServer(t, write("HTTP/1.1 500 Internal Server Error\r\nContent-Length: 8388608\r\n\r\n", strings.Repeat(megabyte, 8)))
		c := newFaultClient(t, s.url)
		wantError(t, within(t, 10*time.Second, listProjects(c)), "GET /projects", "HTTP 500", "larger than 1 MiB")
	})
}

// TestFaults_slowServers: a request ends at its timeout, also while the answer drips in, and a
// slow answer that comes in time is read.
func TestFaults_slowServers(t *testing.T) {
	old := requestTimeout
	requestTimeout = 500 * time.Millisecond
	t.Cleanup(func() { requestTimeout = old })

	t.Run("never answers", func(t *testing.T) {
		s := newRawServer(t, func(_ net.Conn, _ string, done <-chan struct{}) { <-done })
		c := newFaultClient(t, s.url)
		err := within(t, 5*time.Second, listProjects(c))
		wantError(t, err, "GET /projects", "no answer in 500ms")
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want context.DeadlineExceeded", err)
		}
		// A change may still happen in Coolify after the timeout.
		wantError(t, within(t, 5*time.Second, createProject(c)), "POST /projects", "no answer in 500ms", "may still do the change")
	})

	t.Run("a drip that never ends", func(t *testing.T) {
		s := newRawServer(t, func(conn net.Conn, _ string, done <-chan struct{}) {
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 100000\r\n\r\n["))
			for {
				select {
				case <-done:
					return
				case <-time.After(20 * time.Millisecond):
				}
				if _, err := conn.Write([]byte(" ")); err != nil {
					return
				}
			}
		})
		c := newFaultClient(t, s.url)
		wantError(t, within(t, 5*time.Second, listProjects(c)), "GET /projects", "no answer in 500ms")
	})

	t.Run("a slow answer in time", func(t *testing.T) {
		requestTimeout = 5 * time.Second
		s := newRawServer(t, func(conn net.Conn, _ string, _ <-chan struct{}) {
			time.Sleep(200 * time.Millisecond)
			_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 15\r\n\r\n"))
			for _, part := range []string{`[{"uuid"`, `:"p1"}]`} {
				time.Sleep(200 * time.Millisecond)
				_, _ = conn.Write([]byte(part))
			}
		})
		c := newFaultClient(t, s.url)
		projects, err := c.ListProjects(t.Context())
		if err != nil || len(projects) != 1 || projects[0].UUID != "p1" {
			t.Errorf("ListProjects = %v, %v; want p1", projects, err)
		}
	})
}

// TestFaults_answersThatAreNotJSON: the API answers JSON. Anything else in a 2xx answer (a page of
// a proxy, an empty body where an object is expected) is an error, not a success with zero values.
// The Content-Type does not matter: the body does.
func TestFaults_answersThatAreNotJSON(t *testing.T) {
	answer := func(status, contentType, body string) func(net.Conn, string, <-chan struct{}) {
		return write(fmt.Sprintf("HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n%s", status, contentType, len(body), body))
	}
	const page = "<!DOCTYPE html><html><head><title>502 Bad Gateway</title></head><body>nginx</body></html>"
	tests := []struct {
		name   string
		answer func(net.Conn, string, <-chan struct{})
		call   func(*Client) func() error
		// request and want describe the error; want nil expects success.
		request string
		want    []string
	}{
		{"invalid JSON", answer("200 OK", "application/json", `[{"uuid":"p1"`), listProjects, "GET /projects", []string{"not valid JSON", "unexpected end of JSON input"}},
		{"a page with 200 where JSON is expected", answer("200 OK", "text/html", page), listProjects, "GET /projects", []string{"the answer is not JSON", "<!DOCTYPE html>"}},
		{"a page with 200 for a delete", answer("200 OK", "text/html; charset=UTF-8", page), func(c *Client) func() error {
			return func() error { return c.DeleteProject(context.Background(), "p1") }
		}, "DELETE /projects/p1", []string{"the answer is not JSON"}},
		{"an empty 200 where JSON is expected", answer("200 OK", "application/json", ""), createProject, "POST /projects", []string{"the answer is empty"}},
		{"a 502 page of a proxy", answer("502 Bad Gateway", "text/html", page), listProjects, "GET /projects", []string{"HTTP 502", "502 Bad Gateway"}},
		{"a 503 without a body", answer("503 Service Unavailable", "text/plain", ""), listProjects, "GET /projects", []string{"HTTP 503"}},
		{"JSON with another Content-Type", answer("200 OK", "text/plain", `[{"uuid":"p1"}]`), listProjects, "", nil},
		{"JSON without a Content-Type", write("HTTP/1.1 200 OK\r\nContent-Length: 15\r\n\r\n[{\"uuid\":\"p1\"}]"), listProjects, "", nil},
		{"an empty 200 for a delete", answer("200 OK", "application/json", ""), func(c *Client) func() error {
			return func() error { return c.DeleteProject(context.Background(), "p1") }
		}, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newFaultClient(t, newRawServer(t, tt.answer).url)
			err := within(t, 10*time.Second, tt.call(c))
			if tt.want == nil {
				if err != nil {
					t.Errorf("error = %v, want none", err)
				}
				return
			}
			wantError(t, err, tt.request, tt.want...)
			if IsNotFound(err) {
				t.Errorf("IsNotFound(%v) = true", err)
			}
		})
	}
}

// TestFaults_tooManyRequests: a 429 is sent again a few times, after Retry-After, and never
// after the context ends.
func TestFaults_tooManyRequests(t *testing.T) {
	old := retryBackoff
	retryBackoff = 5 * time.Millisecond
	t.Cleanup(func() { retryBackoff = old })
	tooMany := func(retryAfter string) func(net.Conn, string, <-chan struct{}) {
		return write("HTTP/1.1 429 Too Many Requests\r\nRetry-After: " + retryAfter +
			"\r\nContent-Type: application/json\r\nContent-Length: 32\r\n\r\n{\"message\":\"Too Many Attempts.\"}")
	}

	t.Run("a storm ends after maxAttempts", func(t *testing.T) {
		s := newRawServer(t, tooMany("0"))
		c := newFaultClient(t, s.url)
		wantError(t, within(t, 10*time.Second, createProject(c)), "POST /projects", "HTTP 429: Too Many Attempts.")
		if n := s.connections.Load(); n != maxAttempts {
			t.Errorf("sent %d times, want %d", n, maxAttempts)
		}
	})

	t.Run("Retry-After is honoured", func(t *testing.T) {
		var calls atomic.Int32
		s := newRawServer(t, func(conn net.Conn, head string, done <-chan struct{}) {
			if calls.Add(1) == 1 {
				tooMany("1")(conn, head, done)
				return
			}
			write("HTTP/1.1 201 Created\r\nContent-Length: 13\r\n\r\n{\"uuid\":\"p1\"}")(conn, head, done)
		})
		c := newFaultClient(t, s.url)
		start := time.Now()
		if err := within(t, 10*time.Second, createProject(c)); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited < time.Second {
			t.Errorf("sent again after %v, want the Retry-After of 1s", waited)
		}
	})

	t.Run("a cancel ends the wait", func(t *testing.T) {
		s := newRawServer(t, tooMany("30"))
		c := newFaultClient(t, s.url)
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		err := within(t, 5*time.Second, func() error {
			_, err := c.ListProjects(ctx)
			return err
		})
		wantError(t, err, "GET /projects", "context deadline exceeded")
		if n := s.connections.Load(); n != 1 {
			t.Errorf("sent %d times, want 1", n)
		}
	})
}

// TestFaults_redirectsAreNotFollowed: a redirect is an error for every method and status. The
// token and the body would go to the other host, and a POST would turn into a GET.
func TestFaults_redirectsAreNotFollowed(t *testing.T) {
	other := newRawServer(t, write("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n[]"))
	calls := map[string]func(*Client) func() error{
		"GET /projects":  listProjects,
		"POST /projects": createProject,
		"PATCH /projects/p": func(c *Client) func() error {
			return func() error { return c.UpdateProject(context.Background(), "p", UpdateProjectRequest{}) }
		},
		"DELETE /projects/p": func(c *Client) func() error {
			return func() error { return c.DeleteProject(context.Background(), "p") }
		},
	}
	for _, status := range []string{"301 Moved Permanently", "302 Found", "303 See Other", "307 Temporary Redirect", "308 Permanent Redirect"} {
		for _, location := range []string{other.url + "/api/v1/projects", "/login", "https://coolify.example.com/api/v1/projects"} {
			s := newRawServer(t, write("HTTP/1.1 "+status+"\r\nLocation: "+location+"\r\nContent-Length: 0\r\n\r\n"))
			c := newFaultClient(t, s.url)
			for request, call := range calls {
				t.Run(status+" "+request+" to "+location, func(t *testing.T) {
					err := within(t, 10*time.Second, call(c))
					wantError(t, err, request, "HTTP "+status[:3]+" redirect to "+fmt.Sprintf("%q", location))
				})
			}
		}
	}
	time.Sleep(100 * time.Millisecond)
	if n := other.connections.Load(); n != 0 {
		t.Errorf("%d requests went to the other host", n)
	}
}

// TestFaults_theTokenIsOnlyInItsHeader: the token goes out only in the Authorization header, not
// in the path, the query or another header, and no error shows it.
func TestFaults_theTokenIsOnlyInItsHeader(t *testing.T) {
	var mu sync.Mutex
	var heads []string
	s := newRawServer(t, func(conn net.Conn, head string, done <-chan struct{}) {
		mu.Lock()
		heads = append(heads, head)
		mu.Unlock()
		write("HTTP/1.1 200 OK\r\nContent-Length: 15\r\n\r\n{\"uuid\":\"p1\"}  ")(conn, head, done)
	})
	c := newFaultClient(t, s.url)
	if _, err := c.GetProject(t.Context(), "p1"); err != nil {
		t.Error(err)
	}
	if _, err := c.CreateProject(t.Context(), CreateProjectRequest{Name: "x"}); err != nil {
		t.Error(err)
	}
	if err := c.DeleteApplicationWithOptions(t.Context(), "a1", DeleteApplicationOptions{DeleteVolumes: true}); err != nil {
		t.Error(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(heads) != 3 {
		t.Fatalf("%d requests, want 3", len(heads))
	}
	for _, head := range heads {
		var withToken []string
		for line := range strings.Lines(head) {
			if strings.Contains(strings.ToLower(line), "faulttesttoken") {
				withToken = append(withToken, strings.TrimSpace(line))
			}
			if name, value, _ := strings.Cut(line, ":"); strings.EqualFold(name, "user-agent") && strings.TrimSpace(value) != "terraform-provider-coolify/test" {
				t.Errorf("User-Agent = %q", value)
			}
		}
		if len(withToken) != 1 || withToken[0] != "Authorization: Bearer "+faultToken {
			t.Errorf("lines with the token = %q, want only the Authorization header\n%s", withToken, head)
		}
	}

	// The errors of failed requests (within checks each one) do not show the token.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := "http://" + ln.Addr().String()
	_ = ln.Close()
	for _, url := range []string{refused, newRawServer(t, write()).url, newRawServer(t, write("HTTP/1.1 302 Found\r\nLocation: /x\r\n\r\n")).url} {
		if err := within(t, 10*time.Second, createProject(newFaultClient(t, url))); err == nil {
			t.Errorf("%s: no error", url)
		}
	}
}

// TestNew_refusesATokenWithControlCharacters: a token with a control character (a line break at
// the end of a file) can't be sent in a header. New refuses it without showing it.
func TestNew_refusesATokenWithControlCharacters(t *testing.T) {
	for _, token := range []string{faultToken + "\n", faultToken + "\r\n", "\t" + faultToken, "9|Fault\x00Test", "9|Fault\x7fTest", "9|FaultTöken"} {
		_, err := New(Config{Endpoint: "https://coolify.example.com/api/v1", Token: token})
		if !errors.Is(err, ErrInvalidToken) || !strings.Contains(err.Error(), "characters that a Coolify API token can't have") {
			t.Errorf("New(%q) error = %v, want the token error", token, err)
		}
		if err != nil && strings.Contains(err.Error(), "Fault") {
			t.Errorf("the error shows the token: %v", err)
		}
	}
	if _, err := New(Config{Endpoint: "https://coolify.example.com/api/v1", Token: faultToken}); err != nil {
		t.Errorf("New with a valid token: %v", err)
	}
}
