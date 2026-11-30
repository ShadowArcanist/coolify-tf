package provider

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// coolifyEmulator is the Coolify emulator: an in-memory Coolify API for the TestProject_*
// tests. It behaves like Coolify v4.7.10 for the endpoints the provider uses
// (app/Http/Controllers/Api/ProjectController.php, bootstrap/helpers/api.php,
// app/Support/ValidationPatterns.php): status codes, answer shapes, 422 for
// unknown fields, Laravel's TrimStrings/ConvertEmptyStringsToNull input
// handling and null for a missing description.
//
// newCoolifyEmulator points COOLIFY_ENDPOINT/COOLIFY_TOKEN at it, so the same
// test cases run against the emulator and against a real instance.
//
// At the end of the test it fails if any request was rejected (4xx/5xx other
// than 404 on GET/DELETE) or did not carry the expected headers: the "API accepts every
// request" check of the resource contract.
type coolifyEmulator struct {
	t     *testing.T
	token string

	// expectRejections lets a test that provokes an API error skip the accepted check.
	expectRejections bool
	// failReadAfterCreate answers 500 to the first GET of a project that was just created
	// (a read-back that fails after the create worked).
	failReadAfterCreate bool
	justCreated         string

	mu       sync.Mutex
	nextID   int
	projects map[string]*emulatedProject
	requests []emulatedRequest
}

type emulatedProject struct {
	ID          int
	UUID        string
	Name        string
	Description *string // null when missing (v4.7; v4.4 stored "")
	CreatedAt   string
}

type emulatedRequest struct {
	Method, Path, Body string
	Status             int
	Header             http.Header
}

const emulatorDevkitRun = "emulator-run"

func newCoolifyEmulator(t *testing.T) *coolifyEmulator {
	t.Helper()
	f := &coolifyEmulator{t: t, token: "emulator-token", projects: map[string]*emulatedProject{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Setenv(EnvEndpoint, srv.URL+"/api/v1")
	t.Setenv(EnvToken, f.token)
	t.Setenv(EnvDevkitRun, emulatorDevkitRun)
	t.Cleanup(func() {
		srv.Close()
		f.checkRequests()
	})
	return f
}

func (f *coolifyEmulator) checkRequests() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		f.t.Error("Coolify emulator received no requests")
	}
	for _, r := range f.requests {
		// 404 on GET/DELETE means "already gone" (Read after a delete, CheckDestroy,
		// and destroy without refresh after the project was deleted outside Terraform).
		gone := r.Status == http.StatusNotFound && (r.Method == http.MethodGet || r.Method == http.MethodDelete)
		rejected := r.Status >= 400 && !gone
		if rejected && !f.expectRejections {
			f.t.Errorf("API rejected %s %s with %d (body %s)", r.Method, r.Path, r.Status, r.Body)
		}
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "terraform-provider-coolify/") {
			f.t.Errorf("%s %s: User-Agent = %q, want terraform-provider-coolify/<version>", r.Method, r.Path, ua)
		}
		if got := r.Header.Get("X-Devkit-Run"); got != emulatorDevkitRun {
			f.t.Errorf("%s %s: X-Devkit-Run = %q, want %q", r.Method, r.Path, got, emulatorDevkitRun)
		}
	}
}

// statusRecorder remembers the status code for the request log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (f *coolifyEmulator) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.route(rec, r, body)
	f.requests = append(f.requests, emulatedRequest{
		Method: r.Method, Path: r.URL.Path, Body: string(body), Status: rec.status, Header: r.Header.Clone(),
	})
}

func (f *coolifyEmulator) route(w http.ResponseWriter, r *http.Request, body []byte) {
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Unauthenticated."})
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	switch {
	case path == "/projects" && r.Method == http.MethodPost:
		f.createProject(w, r, body)
	case strings.HasPrefix(path, "/projects/") && !strings.Contains(path[len("/projects/"):], "/"):
		uuid := path[len("/projects/"):]
		switch r.Method {
		case http.MethodGet:
			f.getProject(w, uuid)
		case http.MethodPatch:
			f.updateProject(w, r, uuid, body)
		case http.MethodDelete:
			f.deleteProject(w, uuid)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
		}
	default:
		// The emulator only knows the project endpoints; anything else is a test bug.
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
}

var (
	// ValidationPatterns::NAME_PATTERN and DESCRIPTION_PATTERN.
	emulatorNamePattern        = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\-_.@/&()#,:+]+$`)
	emulatorDescriptionPattern = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\-_.,!?()'"+=*@/&]+$`)
)

// readInput copies validateIncomingRequest() and Laravel's global
// TrimStrings and ConvertEmptyStringsToNull middleware.
func readInput(w http.ResponseWriter, r *http.Request, body []byte) (map[string]any, bool) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request.", "error": "Content-Type must be application/json."})
		return nil, false
	}
	var input map[string]any
	if err := json.Unmarshal(body, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request.", "error": "Invalid JSON."})
		return nil, false
	}
	if len(input) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Invalid request.", "error": "Empty JSON."})
		return nil, false
	}
	for k, v := range input {
		if s, ok := v.(string); ok {
			s = strings.TrimSpace(s)
			if s == "" {
				input[k] = nil
			} else {
				input[k] = s
			}
		}
	}
	return input, true
}

// validateProject copies the validator and the allowed-fields check of
// create_project and update_project. It writes the 422 answer and returns
// false when the input is invalid.
func validateProject(w http.ResponseWriter, input map[string]any, nameRequired bool) bool {
	errs := map[string][]string{}
	addErr := func(field, msg string) { errs[field] = append(errs[field], msg) }

	switch name := input["name"].(type) {
	case nil:
		if nameRequired {
			addErr("name", "The name field is required.")
		}
	case string:
		if n := utf8.RuneCountInString(name); n < 3 {
			addErr("name", "The name must be at least 3 characters.")
		} else if n > 255 {
			addErr("name", "The name may not be greater than 255 characters.")
		}
		if !emulatorNamePattern.MatchString(name) {
			addErr("name", "The name may only contain letters (including Unicode), numbers, spaces, and these characters: - _ . / @ & ( ) # , : +")
		}
	default:
		addErr("name", "The name field must be a string.")
	}

	switch desc := input["description"].(type) {
	case nil:
	case string:
		if utf8.RuneCountInString(desc) > 255 {
			addErr("description", "The description may not be greater than 255 characters.")
		}
		if !emulatorDescriptionPattern.MatchString(desc) {
			addErr("description", "The description may only contain letters (including Unicode), numbers, spaces, and common punctuation: - _ . , ! ? ( ) ' \" + = * / @ &")
		}
	default:
		addErr("description", "The description field must be a string.")
	}

	var extra []string
	for k := range input {
		if k != "name" && k != "description" {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		addErr(k, "This field is not allowed.")
	}

	if len(errs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": errs})
		return false
	}
	return true
}

func (f *coolifyEmulator) createProject(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateProject(w, input, true) {
		return
	}
	f.nextID++
	p := &emulatedProject{
		ID:   f.nextID,
		UUID: emulatorUUID(),
		Name: stringOrEmpty(input["name"]),
		// The model mutator keeps null as null (v4.7; strip_tags only runs on a string).
		Description: stringOrNil(input["description"]),
		CreatedAt:   time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.projects[p.UUID] = p
	f.justCreated = p.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": p.UUID})
}

func (f *coolifyEmulator) getProject(w http.ResponseWriter, uuid string) {
	if f.failReadAfterCreate && uuid == f.justCreated {
		f.failReadAfterCreate = false
		writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Server Error"})
		return
	}
	p, ok := f.projects[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":          p.ID,
		"uuid":        p.UUID,
		"name":        p.Name,
		"description": p.Description,
		"team_id":     0,
		"created_at":  p.CreatedAt,
		"updated_at":  p.CreatedAt,
		// Project::booted() creates a "production" environment for every project.
		"environments": []map[string]any{{
			"id": p.ID, "uuid": p.UUID + "env", "name": "production", "project_id": p.ID, "description": nil,
			"created_at": p.CreatedAt, "updated_at": p.CreatedAt,
		}},
	})
}

func (f *coolifyEmulator) updateProject(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateProject(w, input, false) {
		return
	}
	p, ok := f.projects[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	// $project->update($request->only(['name', 'description'])) only touches sent keys.
	if v, ok := input["name"]; ok {
		p.Name = stringOrEmpty(v)
	}
	if v, ok := input["description"]; ok {
		p.Description = stringOrNil(v)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": p.UUID, "name": p.Name, "description": p.Description})
}

func (f *coolifyEmulator) deleteProject(w http.ResponseWriter, uuid string) {
	if _, ok := f.projects[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	delete(f.projects, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Project deleted."})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func stringOrEmpty(v any) string {
	s, _ := v.(string)
	return s
}

func stringOrNil(v any) *string {
	if s, ok := v.(string); ok {
		return &s
	}
	return nil
}

// emulatorUUID returns a random lowercase id like the uuids Coolify returns.
func emulatorUUID() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}
