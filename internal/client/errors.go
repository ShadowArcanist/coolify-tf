package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// APIError is returned for every non-2xx answer of the Coolify API.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	// Message is the "message" field of the answer, verbatim (e.g. "Project not found.").
	Message string
	// Errors holds the per-field validation errors of a 422 answer, verbatim.
	Errors map[string][]string
	// Body is the raw answer, used when it is not the usual JSON shape.
	Body string
	// Raw is the whole answer, for callers that need more than the message and the field errors
	// (e.g. the conflict of a DNS record).
	Raw []byte
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s: HTTP %d", e.Method, e.Path, e.StatusCode)
	switch {
	case e.Message != "":
		b.WriteString(": " + e.Message)
	case e.Body != "":
		b.WriteString(": " + e.Body)
	}
	fields := make([]string, 0, len(e.Errors))
	for field := range e.Errors {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	for _, field := range fields {
		fmt.Fprintf(&b, "\n  %s: %s", field, strings.Join(e.Errors[field], " "))
	}
	return b.String()
}

// IsNotFound reports whether err is Coolify's answer that the object does not exist: status 404
// with a JSON message such as "Project not found.". Other 404 answers are not: the HTML page of a
// proxy (wrong endpoint) or Laravel's "The route ... could not be found." (a Coolify version
// without the route). Taking those as "deleted" would make Terraform create everything again.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound &&
		apiErr.Message != "" && !strings.HasPrefix(apiErr.Message, "The route ")
}

// IsConflict reports whether err is Coolify's 409 answer, e.g. "Environment variable already
// exists." or "Tag with this name already exists.".
func IsConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict
}

func newAPIError(method, path string, status int, body []byte) *APIError {
	e := &APIError{Method: method, Path: path, StatusCode: status, Raw: body}
	var payload struct {
		Message string `json:"message"`
		// Field errors are a list of strings ({"name": ["..."]}) from the Laravel
		// validator, but some checks send a single string ({"dockerfile": "..."}).
		Errors map[string]json.RawMessage `json:"errors"`
		// Some endpoints put the detail in "error" (e.g. 400 "Invalid request.").
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && payload.Message != "" {
		e.Message = payload.Message
		if payload.Error != "" {
			e.Message += " " + payload.Error
		}
		for field, raw := range payload.Errors {
			var list []string
			var single string
			switch {
			case json.Unmarshal(raw, &list) == nil:
			case json.Unmarshal(raw, &single) == nil:
				list = []string{single}
			default:
				list = []string{string(raw)}
			}
			if e.Errors == nil {
				e.Errors = map[string][]string{}
			}
			e.Errors[field] = list
		}
		return e
	}
	const maxBody = 1000
	e.Body = strings.TrimSpace(string(body))
	if len(e.Body) > maxBody {
		e.Body = e.Body[:maxBody] + "..."
	}
	return e
}
