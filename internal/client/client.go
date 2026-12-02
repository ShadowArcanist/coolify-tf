// Package client is a small typed client for the Coolify API (v4.7.10).
//
// It is written by hand on purpose: only the endpoints the provider uses are
// here, and every request type lists exactly the fields the endpoint accepts
// (Coolify answers 422 "This field is not allowed." for anything else).
// See api/openapi.json and AGENTS.md.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// DevkitRunHeader groups recorded API calls of one test run in the devkit.
// It is only sent when Config.DevkitRun is set (env DEVKIT_RUN).
const DevkitRunHeader = "X-Devkit-Run"

// DevkitTestHeader names the acceptance test that made a call, so the devkit can tell the calls of
// tests apart that run at the same time. It is only sent when Config.DevkitTest is set
// (env DEVKIT_TEST).
const DevkitTestHeader = "X-Devkit-Test"

// Config configures a Client.
type Config struct {
	// Endpoint is the base URL of the API, e.g. https://coolify.example.com/api/v1.
	Endpoint string
	// Token is the Coolify API token, sent as a Bearer token.
	Token string
	// UserAgent is sent as the User-Agent header.
	UserAgent string
	// DevkitRun, when not empty, is sent as the X-Devkit-Run header.
	DevkitRun string
	// DevkitTest, when not empty, is sent as the X-Devkit-Test header.
	DevkitTest string
}

// Client talks to the Coolify API.
type Client struct {
	endpoint   string
	token      string
	userAgent  string
	devkitRun  string
	devkitTest string
	httpClient *http.Client

	versionMu sync.Mutex
	version   string // the instance version, see Version

	cloudDeletes cloudDeletes // see CloudDeleteWait
}

// TestedVersion is the Coolify version that the client and the provider are written and tested
// for: the tag in api/README.md (TestTestedVersionMatchesSpec keeps them equal).
const TestedVersion = "4.7.10"

// Coolify answers 429 when a token sends more requests than API_RATE_LIMIT (200 per minute by
// default). The throttle runs before the controller, so every method can be sent again.
const (
	maxAttempts  = 5
	maxRetryWait = 60 * time.Second
)

// maxResponseSize limits how much of an answer the client reads. The biggest Coolify answers (a
// service with its Compose file, a list of all tags) are far smaller.
var maxResponseSize = 32 << 20

// retryBackoff is the shortest wait before the first retry; it doubles for every retry. At the
// end of a rate limit window Coolify answers Retry-After: 0, and a retry in the same second gets
// 429 again. Tests make it shorter.
var retryBackoff = time.Second

// ErrInvalidToken is the error of New for a token that no request can carry.
var ErrInvalidToken = errors.New("invalid token")

// New validates cfg and returns a Client.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("endpoint %q is not a valid http(s) URL, expected something like https://coolify.example.com/api/v1", cfg.Endpoint)
	}
	// Without /api/v1 the requests reach the web routes of Coolify, which also answer 404 with a
	// JSON message: the provider would take every resource as deleted outside Terraform.
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/api/v1") {
		return nil, fmt.Errorf("endpoint %q must end with /api/v1, e.g. https://coolify.example.com/api/v1", cfg.Endpoint)
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("%w: it is empty", ErrInvalidToken)
	}
	// A Coolify token is "<id>|<letters and digits>". A line break (from file() without
	// trimspace()) can't go into a header: every request would fail with an unclear error.
	if strings.ContainsFunc(cfg.Token, func(r rune) bool { return r < ' ' || r > '~' }) {
		return nil, fmt.Errorf("%w: it has characters that a Coolify API token can't have (a line break, a control character "+
			"or a non-ASCII character): copy it again from Coolify, and use trimspace() when you read it with file()", ErrInvalidToken)
	}
	// No Timeout here: send gives every request a deadline (requestTimeout, or a longer one for
	// the few slow calls). The API does not redirect. A redirect means a wrong endpoint (e.g. http
	// to https), and following it turns a POST, PATCH or DELETE into a GET that "succeeds", or
	// takes the token to another host. The default transport verifies TLS certificates.
	httpClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{
		endpoint:   strings.TrimRight(cfg.Endpoint, "/"),
		token:      cfg.Token,
		userAgent:  cfg.UserAgent,
		devkitRun:  cfg.DevkitRun,
		devkitTest: cfg.DevkitTest,
		httpClient: httpClient,
	}, nil
}

// requestTimeout limits one request. slowRequestTimeout is for the calls that wait for an
// outside service inside the request (cloud server creates wait for the machine's IP).
var (
	requestTimeout     = 60 * time.Second
	slowRequestTimeout = 5 * time.Minute
)

// do sends a JSON request and decodes a JSON response into out (if not nil).
// Any non-2xx answer is returned as *APIError. A 429 is sent again after the Retry-After wait.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	return c.doWithTimeout(ctx, requestTimeout, method, path, in, out)
}

// doWithTimeout is do with another limit for each attempt.
func (c *Client) doWithTimeout(ctx context.Context, timeout time.Duration, method, path string, in, out any) error {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return fmt.Errorf("encoding request body: %w", err)
		}
	}
	respBody, err := c.roundTrip(ctx, timeout, method, path, payload)
	if err != nil {
		return err
	}
	if err := checkJSON(respBody, out != nil); err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("%s %s: decoding response: %w", method, path, err)
	}
	return nil
}

// checkJSON returns an error when a 2xx answer is not JSON. Coolify's API answers every call
// with JSON (a message for a change without data), so anything else comes from something in
// front of it: the page of a proxy or a login portal. Taking that as success would set an empty
// ID, or remove a resource from the state that still exists. An empty answer is an error only
// when the caller expects data.
func checkJSON(body []byte, wantData bool) error {
	trimmed := bytes.TrimSpace(body)
	switch {
	case len(trimmed) == 0:
		if wantData {
			return errors.New("the answer is empty, expected JSON: check that the endpoint is the Coolify API")
		}
		return nil
	case json.Valid(trimmed):
		return nil
	case trimmed[0] == '{' || trimmed[0] == '[':
		// Not quoted: a cut answer can hold secrets.
		var v any
		return fmt.Errorf("the answer is not valid JSON: %w", json.Unmarshal(trimmed, &v))
	}
	const show = 80
	start := string(trimmed[:min(len(trimmed), show)])
	if len(trimmed) > show {
		start += "..."
	}
	return fmt.Errorf("the answer is not JSON, it starts with %q: check that the endpoint is the Coolify API", start)
}

// roundTrip sends the request, sends it again after a 429, and returns the body of a 2xx answer.
func (c *Client) roundTrip(ctx context.Context, timeout time.Duration, method, path string, payload []byte) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		start := time.Now()
		resp, respBody, err := c.send(ctx, timeout, method, path, payload)
		// TF_LOG=DEBUG shows each request: method, path, status and time. Never the token or a
		// body: both can hold secrets.
		fields := map[string]any{"method": method, "path": path, "attempt": attempt, "duration_ms": time.Since(start).Milliseconds()}
		if err != nil {
			fields["error"] = err.Error()
			tflog.Debug(ctx, "Coolify API request failed", fields)
			return nil, err
		}
		fields["status"] = resp.StatusCode
		tflog.Debug(ctx, "Coolify API request", fields)

		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxAttempts {
			if wait, ok := retryWait(resp.Header.Get("Retry-After"), attempt); ok {
				tflog.Info(ctx, "Coolify API rate limit: sending the request again", map[string]any{
					"method": method, "path": path, "wait_ms": wait.Milliseconds()})
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil, fmt.Errorf("%s %s: %w", method, path, ctx.Err())
				case <-timer.C:
				}
				continue
			}
		}

		if resp.StatusCode >= 300 && resp.StatusCode <= 399 {
			return nil, fmt.Errorf("%s %s: HTTP %d redirect to %q: set the endpoint to the API URL itself (https, ending with /api/v1)",
				method, path, resp.StatusCode, resp.Header.Get("Location"))
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			return nil, newAPIError(method, path, resp.StatusCode, respBody)
		}
		return respBody, nil
	}
}

// send sends one request and reads the whole answer.
func (c *Client) send(parent context.Context, timeout time.Duration, method, path string, payload []byte) (*http.Response, []byte, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, body)
	if err != nil {
		return nil, nil, fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if c.devkitRun != "" {
		req.Header.Set(DevkitRunHeader, c.devkitRun)
	}
	if c.devkitTest != "" {
		req.Header.Set(DevkitTestHeader, c.devkitTest)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, requestError(parent, method, path, timeout, err)
	}
	defer resp.Body.Close()

	// The status stays in the error: a proxy's 5xx page can be large too.
	tooLarge := func() error {
		return fmt.Errorf("%s %s: HTTP %d: the answer is larger than %d MiB, which no Coolify API answer is: check the endpoint",
			method, path, resp.StatusCode, maxResponseSize>>20)
	}
	if resp.ContentLength > int64(maxResponseSize) {
		return nil, nil, tooLarge()
	}
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxResponseSize)+1))
	if err != nil {
		return nil, nil, requestError(parent, method, path, timeout, fmt.Errorf("reading response: %w", err))
	}
	if len(respBody) > maxResponseSize {
		return nil, nil, tooLarge()
	}
	return resp, respBody, nil
}

// retryWait returns how long to wait before the next attempt: the Retry-After header (seconds,
// as Laravel sends it), but at least the backoff of this attempt. It reports false when
// Retry-After is longer than maxRetryWait: Coolify blocks a token for minutes after too many
// failed requests, and waiting that long helps nobody.
func retryWait(header string, attempt int) (time.Duration, bool) {
	wait := retryBackoff << (attempt - 1)
	if seconds, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && seconds >= 0 {
		if after := time.Duration(seconds) * time.Second; after > maxRetryWait {
			return 0, false
		} else if after > wait {
			wait = after
		}
	}
	return wait, true
}

// requestError adds the request to err. When the timeout of the request ended it (not the
// caller's context), it says so: Coolify can still do a change after the provider gave up.
func requestError(parent context.Context, method, path string, timeout time.Duration, err error) error {
	if !errors.Is(err, context.DeadlineExceeded) || parent.Err() != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	hint := ""
	if method != http.MethodGet {
		hint = ": Coolify may still do the change, check it before you apply again"
	}
	return fmt.Errorf("%s %s: no answer in %v%s: %w", method, path, timeout, hint, context.DeadlineExceeded)
}
