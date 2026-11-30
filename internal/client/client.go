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
	"strings"
	"time"
)

// DevkitRunHeader groups recorded API calls of one test run in the devkit.
// It is only sent when Config.DevkitRun is set (env DEVKIT_RUN).
const DevkitRunHeader = "X-Devkit-Run"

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
	// HTTPClient is optional; a client with a 60 second timeout is used when nil.
	HTTPClient *http.Client
}

// Client talks to the Coolify API.
type Client struct {
	endpoint   string
	token      string
	userAgent  string
	devkitRun  string
	httpClient *http.Client
}

// New validates cfg and returns a Client.
func New(cfg Config) (*Client, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("endpoint %q is not a valid http(s) URL, expected something like https://coolify.example.com/api/v1", cfg.Endpoint)
	}
	if cfg.Token == "" {
		return nil, errors.New("token is empty")
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	return &Client{
		endpoint:   strings.TrimRight(cfg.Endpoint, "/"),
		token:      cfg.Token,
		userAgent:  cfg.UserAgent,
		devkitRun:  cfg.DevkitRun,
		httpClient: httpClient,
	}, nil
}

// do sends a JSON request and decodes a JSON response into out (if not nil).
// Any non-2xx answer is returned as *APIError.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encoding request body: %w", err)
		}
		body = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, body)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	if c.devkitRun != "" {
		req.Header.Set(DevkitRunHeader, c.devkitRun)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("%s %s: reading response: %w", method, path, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return newAPIError(method, path, resp.StatusCode, respBody)
	}

	if out == nil || len(respBody) == 0 {
		return nil
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("%s %s: decoding response: %w", method, path, err)
	}
	return nil
}
