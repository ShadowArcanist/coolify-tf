package provider

import (
	"bytes"
	"crypto/dsa" //nolint:staticcheck // Coolify refuses DSA keys; the emulator must detect them.
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

// coolifyEmulator is the Coolify emulator: an in-memory Coolify API for the emulator tests
// (TestProject_*, TestPrivateKey_*). It behaves like Coolify v4.7.10 for the endpoints the
// provider uses (app/Http/Controllers/Api/ProjectController.php and SecurityController.php,
// bootstrap/helpers/api.php,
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
	// failReadAfterCreate answers 500 to the first GET of a project or private key that
	// was just created (a read-back that fails after the create worked).
	failReadAfterCreate bool
	justCreated         string

	mu           sync.Mutex
	nextID       int
	projects     map[string]*emulatedProject
	environments map[string]*emulatedEnvironment // by uuid, for all projects
	privateKeys  map[string]*emulatedPrivateKey
	servers      map[string]*emulatedServer
	destinations map[string]*emulatedDestination
	applications map[string]*emulatedApplication
	databases    map[string]*emulatedDatabase
	// deployAbility gives the token the deploy permission. Off, like the CI token.
	deployAbility bool
	requests      []emulatedRequest
}

type emulatedProject struct {
	ID          int
	UUID        string
	Name        string
	Description *string // null when missing (v4.7; v4.4 stored "")
	CreatedAt   string
}

type emulatedEnvironment struct {
	ID          int
	UUID        string
	ProjectUUID string
	Name        string
	Description *string
	CreatedAt   string
}

type emulatedServer struct {
	ID             int
	UUID           string
	Name           string
	Description    *string
	IP             string
	Port           int64
	User           string
	PrivateKeyUUID string
	ProxyType      string
	ServerRole     string
	IsReachable    bool
	IsUsable       bool
}

// emulatedDatabase keeps a database as the API returns it (Fields), its hidden fields and its type.
type emulatedDatabase struct {
	UUID, Type, ServerUUID string
	Fields                 map[string]any
	Hidden                 map[string]any // passwords and configuration files
}

// emulatedApplication keeps an application as the API returns it, plus its placement.
type emulatedApplication struct {
	Fields          map[string]any // the GET answer without uuid
	UUID            string
	EnvironmentUUID string
	DestinationUUID string
}

type emulatedDestination struct {
	UUID       string
	Name       string
	Network    string
	ServerUUID string
}

type emulatedPrivateKey struct {
	ID          int
	UUID        string
	Name        string
	Description *string
	PrivateKey  string // as stored: formatPrivateKey() (trimmed, one final newline)
	PublicKey   string
	Fingerprint string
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
	f := &coolifyEmulator{t: t, token: "emulator-token", projects: map[string]*emulatedProject{},
		environments: map[string]*emulatedEnvironment{}, privateKeys: map[string]*emulatedPrivateKey{},
		servers: map[string]*emulatedServer{}, destinations: map[string]*emulatedDestination{},
		applications: map[string]*emulatedApplication{}, databases: map[string]*emulatedDatabase{}}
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
	if uuid, ok := strings.CutPrefix(path, "/projects/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getProject, f.updateProject, f.deleteProject)
		return
	}
	if rest, ok := strings.CutPrefix(path, "/projects/"); ok && f.routeEnvironment(w, r, strings.Split(rest, "/"), body) {
		return
	}
	if uuid, ok := strings.CutPrefix(path, "/applications/"); ok && !strings.Contains(uuid, "/") {
		if r.Method == http.MethodPost && slices.Contains([]string{"dockerimage", "public", "dockerfile", "private-deploy-key"}, uuid) {
			f.createApplication(w, r, uuid, body)
			return
		}
		f.routeItem(w, r, uuid, body, f.getApplication, f.updateApplication, f.deleteApplication)
		return
	}
	if uuid, ok := strings.CutPrefix(path, "/databases/"); ok && !strings.Contains(uuid, "/") {
		if r.Method == http.MethodPost && (uuid == "postgresql" || uuid == "redis") {
			f.createDatabase(w, r, uuid, body)
			return
		}
		f.routeItem(w, r, uuid, body, f.getDatabase, f.updateDatabase, f.deleteDatabase)
		return
	}
	if uuid, ok := strings.CutPrefix(path, "/destinations/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getDestination, f.updateDestination, f.deleteDestination)
		return
	}
	if rest, ok := strings.CutPrefix(path, "/servers/"); ok {
		if serverUUID, ok := strings.CutSuffix(rest, "/destinations"); ok && !strings.Contains(serverUUID, "/") {
			switch r.Method {
			case http.MethodPost:
				f.createDestination(w, r, serverUUID, body)
			case http.MethodGet:
				f.listServerDestinations(w, serverUUID)
			default:
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
			}
			return
		}
	}
	if uuid, ok := strings.CutPrefix(path, "/servers/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getServer, f.updateServer, f.deleteServer)
		return
	}
	if uuid, ok := strings.CutPrefix(path, "/security/keys/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getPrivateKey, f.updatePrivateKey, f.deletePrivateKey)
		return
	}
	switch {
	case path == "/projects" && r.Method == http.MethodPost:
		f.createProject(w, r, body)
	case path == "/projects" && r.Method == http.MethodGet:
		f.listProjects(w)
	case path == "/servers" && r.Method == http.MethodPost:
		f.createServer(w, r, body)
	case path == "/servers" && r.Method == http.MethodGet:
		f.listServers(w)
	case path == "/security/keys" && r.Method == http.MethodPost:
		f.createPrivateKey(w, r, body)
	case path == "/security/keys" && r.Method == http.MethodGet:
		f.listPrivateKeys(w)
	default:
		// The emulator only knows the endpoints the provider uses; anything else is a test bug.
		f.t.Errorf("Coolify emulator: unexpected request %s %s", r.Method, r.URL.Path)
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not found."})
	}
}

// routeItem sends a request for /<things>/{uuid} to the handler of its method.
func (f *coolifyEmulator) routeItem(w http.ResponseWriter, r *http.Request, uuid string, body []byte,
	get func(http.ResponseWriter, string),
	update func(http.ResponseWriter, *http.Request, string, []byte),
	del func(http.ResponseWriter, string),
) {
	switch r.Method {
	case http.MethodGet:
		get(w, uuid)
	case http.MethodPatch:
		update(w, r, uuid, body)
	case http.MethodDelete:
		del(w, uuid)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"message": "Method not allowed."})
	}
}

// failingReadBack answers 500 to the first GET of the thing that was just created, when
// the test asks for it.
func (f *coolifyEmulator) failingReadBack(w http.ResponseWriter, uuid string) bool {
	if !f.failReadAfterCreate || uuid != f.justCreated {
		return false
	}
	f.failReadAfterCreate = false
	writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Server Error"})
	return true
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

// validationErrors collects Laravel validation messages per field.
type validationErrors map[string][]string

func (e validationErrors) add(field, msg string) { e[field] = append(e[field], msg) }

// checkNameDescription copies ValidationPatterns::nameRules() and descriptionRules().
// nameNullable is false for nameRules(required: false, nullable: false): a sent null fails.
func (e validationErrors) checkNameDescription(input map[string]any, nameRequired, nameNullable bool) {
	name, sent := input["name"]
	switch name := name.(type) {
	case nil:
		if nameRequired {
			e.add("name", "The name field is required.")
		} else if sent && !nameNullable {
			e.add("name", "The name field must be a string.")
		}
	case string:
		if n := utf8.RuneCountInString(name); n < 3 {
			e.add("name", "The name must be at least 3 characters.")
		} else if n > 255 {
			e.add("name", "The name may not be greater than 255 characters.")
		}
		if !emulatorNamePattern.MatchString(name) {
			e.add("name", "The name may only contain letters (including Unicode), numbers, spaces, and these characters: - _ . / @ & ( ) # , : +")
		}
	default:
		e.add("name", "The name field must be a string.")
	}

	switch desc := input["description"].(type) {
	case nil:
	case string:
		if utf8.RuneCountInString(desc) > 255 {
			e.add("description", "The description may not be greater than 255 characters.")
		}
		if !emulatorDescriptionPattern.MatchString(desc) {
			e.add("description", "The description may only contain letters (including Unicode), numbers, spaces, and common punctuation: - _ . , ! ? ( ) ' \" + = * / @ &")
		}
	default:
		e.add("description", "The description field must be a string.")
	}
}

// checkAllowed copies the allowed-fields check: every other field is "not allowed".
func (e validationErrors) checkAllowed(input map[string]any, allowed ...string) {
	var extra []string
	for k := range input {
		if !slices.Contains(allowed, k) {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		e.add(k, "This field is not allowed.")
	}
}

// reject writes the 422 answer and returns true when there are errors.
func (e validationErrors) reject(w http.ResponseWriter) bool {
	if len(e) == 0 {
		return false
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.", "errors": map[string][]string(e)})
	return true
}

// validateProject copies the validator and the allowed-fields check of
// create_project and update_project. It writes the 422 answer and returns
// false when the input is invalid.
func validateProject(w http.ResponseWriter, input map[string]any, nameRequired bool) bool {
	errs := validationErrors{}
	errs.checkNameDescription(input, nameRequired, true)
	errs.checkAllowed(input, "name", "description")
	return !errs.reject(w)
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
	// Project::booted() creates a "production" environment for every project.
	f.nextID++
	production := &emulatedEnvironment{ID: f.nextID, UUID: emulatorUUID(), ProjectUUID: p.UUID, Name: "production", CreatedAt: p.CreatedAt}
	f.environments[production.UUID] = production
	f.justCreated = p.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": p.UUID})
}

func (f *coolifyEmulator) getProject(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	p, ok := f.projects[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":           p.ID,
		"uuid":         p.UUID,
		"name":         p.Name,
		"description":  p.Description,
		"team_id":      0,
		"created_at":   p.CreatedAt,
		"updated_at":   p.CreatedAt,
		"environments": f.projectEnvironments(p.UUID),
	})
}

// listProjects copies ProjectController::projects(): id, name, description, uuid.
func (f *coolifyEmulator) listProjects(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, p := range f.projects {
		list = append(list, map[string]any{"id": p.ID, "uuid": p.UUID, "name": p.Name, "description": p.Description})
	}
	writeJSON(w, http.StatusOK, list)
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
	// The project's deleting hook deletes its environments.
	for envUUID, e := range f.environments {
		if e.ProjectUUID == uuid {
			delete(f.environments, envUUID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Project deleted."})
}

// Environments copy the environment functions of app/Http/Controllers/Api/ProjectController.php
// (create_environment, environment_details, update_environment, delete_environment) and
// Environment::customizeName(). An emulated environment never has resources, so delete never
// answers 400.

// routeEnvironment handles /projects/{uuid}/environments (POST), /projects/{uuid}/{env} (GET)
// and /projects/{uuid}/environments/{env} (PATCH, DELETE). It reports false for other paths.
func (f *coolifyEmulator) routeEnvironment(w http.ResponseWriter, r *http.Request, parts []string, body []byte) bool {
	switch {
	case len(parts) == 2 && parts[1] == "environments" && r.Method == http.MethodPost:
		f.createEnvironment(w, r, parts[0], body)
	case len(parts) == 2 && parts[1] != "environments" && r.Method == http.MethodGet:
		f.getEnvironment(w, parts[0], parts[1])
	case len(parts) == 3 && parts[1] == "environments" && r.Method == http.MethodPatch:
		f.updateEnvironment(w, r, parts[0], parts[2], body)
	case len(parts) == 3 && parts[1] == "environments" && r.Method == http.MethodDelete:
		f.deleteEnvironment(w, parts[0], parts[2])
	default:
		return false
	}
	return true
}

func (f *coolifyEmulator) projectEnvironments(projectUUID string) []map[string]any {
	var list []*emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID {
			list = append(list, e)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	out := []map[string]any{}
	for _, e := range list {
		out = append(out, environmentJSON(e))
	}
	return out
}

func environmentJSON(e *emulatedEnvironment) map[string]any {
	return map[string]any{
		"id": e.ID, "uuid": e.UUID, "name": e.Name, "description": e.Description,
		"created_at": e.CreatedAt, "updated_at": e.CreatedAt,
	}
}

// customizeEnvironmentName copies Environment::customizeName().
func customizeEnvironmentName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(strings.ToLower(name)), "/", "-")
}

// findEnvironment looks for the project, then for the environment by name and then by uuid,
// as every environment route does. It writes the 404 and returns nil when one is missing.
func (f *coolifyEmulator) findEnvironment(w http.ResponseWriter, projectUUID, nameOrUUID string) *emulatedEnvironment {
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return nil
	}
	var byUUID *emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID != projectUUID {
			continue
		}
		if e.Name == nameOrUUID {
			return e
		}
		if e.UUID == nameOrUUID {
			byUUID = e
		}
	}
	if byUUID == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment not found."})
	}
	return byUUID
}

// environmentNamed returns another environment of the project with exactly this name.
func (f *coolifyEmulator) environmentNamed(projectUUID, name, exceptUUID string) bool {
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID && e.Name == name && e.UUID != exceptUUID {
			return true
		}
	}
	return false
}

func (f *coolifyEmulator) createEnvironment(w http.ResponseWriter, r *http.Request, projectUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(map[string]any{"name": input["name"]}, true, true) // only the name has rules
	errs.checkAllowed(input, "name")
	if errs.reject(w) {
		return
	}
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	// The check uses the name as sent, before customizeName() changes it.
	name := stringOrEmpty(input["name"])
	if f.environmentNamed(projectUUID, name, "") {
		writeJSON(w, http.StatusConflict, map[string]any{"message": "Environment with this name already exists."})
		return
	}
	f.nextID++
	e := &emulatedEnvironment{
		ID: f.nextID, UUID: emulatorUUID(), ProjectUUID: projectUUID, Name: customizeEnvironmentName(name),
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.environments[e.UUID] = e
	f.justCreated = e.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": e.UUID})
}

func (f *coolifyEmulator) getEnvironment(w http.ResponseWriter, projectUUID, nameOrUUID string) {
	if f.failingReadBack(w, nameOrUUID) {
		return
	}
	e := f.findEnvironment(w, projectUUID, nameOrUUID)
	if e == nil {
		return
	}
	out := environmentJSON(e)
	out["project_id"] = f.projects[projectUUID].ID
	for _, relation := range []string{"applications", "postgresqls", "redis", "mongodbs", "mysqls", "mariadbs", "services"} {
		out[relation] = []any{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (f *coolifyEmulator) updateEnvironment(w http.ResponseWriter, r *http.Request, projectUUID, nameOrUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	errs.checkAllowed(input, "name", "description")
	if errs.reject(w) {
		return
	}
	e := f.findEnvironment(w, projectUUID, nameOrUUID)
	if e == nil {
		return
	}
	if name := stringOrEmpty(input["name"]); name != "" && name != e.Name && f.environmentNamed(projectUUID, name, e.UUID) {
		writeJSON(w, http.StatusConflict, map[string]any{"message": "Environment with this name already exists."})
		return
	}
	// $environment->update($request->only(['name', 'description'])) only touches sent keys.
	if v, sent := input["name"]; sent {
		e.Name = customizeEnvironmentName(stringOrEmpty(v))
	}
	if v, sent := input["description"]; sent {
		e.Description = stringOrNil(v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"uuid": e.UUID, "name": e.Name, "description": e.Description})
}

func (f *coolifyEmulator) deleteEnvironment(w http.ResponseWriter, projectUUID, nameOrUUID string) {
	e := f.findEnvironment(w, projectUUID, nameOrUUID)
	if e == nil {
		return
	}
	delete(f.environments, e.UUID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Environment deleted."})
}

// Private keys copy app/Http/Controllers/Api/SecurityController.php and the saving hook and
// validationError() of app/Models/PrivateKey.php. Go's ssh package parses fewer formats than
// phpseclib (no PuTTY), so the emulator refuses those as invalid keys.

// emulatedKeyCheck copies PrivateKey::validationError() for the key formats Go can parse,
// and returns the public key (OpenSSH, empty comment) and the fingerprint (sha256, base64
// without padding) as phpseclib computes them.
func emulatedKeyCheck(privateKey string) (publicKey, fingerprint, problem string) {
	raw, err := ssh.ParseRawPrivateKey([]byte(privateKey))
	if err != nil {
		return "", "", "The private key is invalid. Paste an unencrypted private key, not a public key or a certificate."
	}
	switch k := raw.(type) {
	case *dsa.PrivateKey:
		return "", "", "DSA keys are not supported. Use an Ed25519 or RSA key."
	case *rsa.PrivateKey:
		if k.N.BitLen() < 2048 {
			return "", "", "RSA keys must have at least 2048 bits."
		}
	}
	signer, err := ssh.NewSignerFromKey(raw)
	if err != nil {
		return "", "", "This key type is not supported. Use an Ed25519, ECDSA (nistp256, nistp384, or nistp521), or RSA key."
	}
	pub := signer.PublicKey()
	// phpseclib writes "<type> <base64> <comment>", so an empty comment leaves a trailing space.
	publicKey = strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pub)), "\n") + " "
	return publicKey, strings.TrimPrefix(ssh.FingerprintSHA256(pub), "SHA256:"), ""
}

// formatPrivateKey copies the helper of the same name in bootstrap/helpers/shared.php.
func formatPrivateKey(key string) string {
	return strings.TrimSpace(key) + "\n"
}

func (f *coolifyEmulator) fingerprintExists(fingerprint, exceptUUID string) bool {
	for _, k := range f.privateKeys {
		if k.Fingerprint == fingerprint && k.UUID != exceptUUID {
			return true
		}
	}
	return false
}

func (f *coolifyEmulator) createPrivateKey(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	switch input["private_key"].(type) {
	case nil:
		errs.add("private_key", "The private key field is required.")
	case string:
	default:
		errs.add("private_key", "The private key field must be a string.")
	}
	if errs.reject(w) { // create_key has no allowed-fields check.
		return
	}

	name := stringOrEmpty(input["name"])
	if name == "" {
		name = "emulated-" + emulatorUUID()[:8] // generate_random_name()
	}
	description := stringOrNil(input["description"])
	if description == nil {
		d := "Created by Coolify via API"
		description = &d
	}
	privateKey := stringOrEmpty(input["private_key"])
	if !strings.HasPrefix(privateKey, "-----BEGIN") {
		if decoded, err := base64.StdEncoding.DecodeString(privateKey); err == nil {
			privateKey = string(decoded)
		}
	}
	privateKey = formatPrivateKey(privateKey)
	publicKey, fingerprint, problem := emulatedKeyCheck(privateKey)
	if problem != "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": problem})
		return
	}
	if f.fingerprintExists(fingerprint, "") {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Private key already exists."})
		return
	}

	f.nextID++
	k := &emulatedPrivateKey{
		ID: f.nextID, UUID: emulatorUUID(), Name: name, Description: description,
		PrivateKey: privateKey, PublicKey: publicKey, Fingerprint: fingerprint,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	f.privateKeys[k.UUID] = k
	f.justCreated = k.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": k.UUID})
}

func (f *coolifyEmulator) getPrivateKey(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	k, ok := f.privateKeys[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
		return
	}
	writeJSON(w, http.StatusOK, privateKeyJSON(k))
}

func (f *coolifyEmulator) listPrivateKeys(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, k := range f.privateKeys {
		list = append(list, privateKeyJSON(k))
	}
	writeJSON(w, http.StatusOK, list)
}

// privateKeyJSON hides private_key: the emulator token has no read:sensitive ability.
func privateKeyJSON(k *emulatedPrivateKey) map[string]any {
	return map[string]any{
		"id":             k.ID,
		"uuid":           k.UUID,
		"name":           k.Name,
		"description":    k.Description,
		"public_key":     k.PublicKey,
		"fingerprint":    k.Fingerprint,
		"is_git_related": false,
		"team_id":        0,
		"created_at":     k.CreatedAt,
		"updated_at":     k.CreatedAt,
	}
}

func (f *coolifyEmulator) updatePrivateKey(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	if v, sent := input["private_key"]; sent {
		if _, isString := v.(string); !isString {
			errs.add("private_key", "The private key field must be a string.")
		}
	}
	errs.checkAllowed(input, "name", "description", "private_key")
	if errs.reject(w) {
		return
	}
	k, ok := f.privateKeys[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
		return
	}

	// $foundKey->update($request->only(...)) only touches sent keys. The saving hook checks
	// a changed key and throws a ValidationException, which the controller answers with 422.
	privateKey, publicKey, fingerprint := k.PrivateKey, k.PublicKey, k.Fingerprint
	if v, sent := input["private_key"]; sent {
		privateKey = formatPrivateKey(stringOrEmpty(v))
		if privateKey != k.PrivateKey {
			var problem string
			publicKey, fingerprint, problem = emulatedKeyCheck(privateKey)
			if problem != "" {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": problem, "errors": map[string][]string{"private_key": {problem}}})
				return
			}
			if f.fingerprintExists(fingerprint, k.UUID) {
				msg := "This private key already exists."
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": msg, "errors": map[string][]string{"private_key": {msg}}})
				return
			}
		}
	}
	k.PrivateKey, k.PublicKey, k.Fingerprint = privateKey, publicKey, fingerprint
	if v, sent := input["name"]; sent {
		k.Name = stringOrEmpty(v)
	}
	if v, sent := input["description"]; sent {
		k.Description = stringOrNil(v)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": k.UUID})
}

func (f *coolifyEmulator) deletePrivateKey(w http.ResponseWriter, uuid string) {
	if _, ok := f.privateKeys[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
		return
	}
	// PrivateKey::isInUse(): servers and applications (the emulator has no git apps).
	inUse := false
	for _, a := range f.applications {
		inUse = inUse || a.Fields["private_key_uuid"] == uuid
	}
	if inUse {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"message": "Private Key is in use and cannot be deleted.",
			"details": "This private key is currently being used by servers, applications, or Git integrations.",
		})
		return
	}
	for _, srv := range f.servers {
		if srv.PrivateKeyUUID == uuid {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"message": "Private Key is in use and cannot be deleted.",
				"details": "This private key is currently being used by servers, applications, or Git integrations.",
			})
			return
		}
	}
	delete(f.privateKeys, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Private Key deleted."})
}

// Servers copy create_server, server_by_uuid, update_server and delete_server of
// app/Http/Controllers/Api/ServersController.php and the ip, port and user mutators of
// app/Models/Server.php. Validation does not connect anywhere: instant_validate marks the
// server reachable and usable at once.

var emulatorServerUserPattern = regexp.MustCompile(`^[a-zA-Z0-9_.][a-zA-Z0-9._-]*$`)

// normalizeServerIP copies Server::normalizeIp(): unsafe characters removed, IPv6 in short form.
func normalizeServerIP(ip string) string {
	ip = regexp.MustCompile(`[^0-9a-zA-Z.:%-]`).ReplaceAllString(ip, "")
	if addr, err := netip.ParseAddr(ip); err == nil && addr.Is6() {
		return addr.String()
	}
	return ip
}

// validateServer copies the validator and the allowed-fields check of create_server
// (create) and update_server.
func validateServer(w http.ResponseWriter, input map[string]any, create bool) bool {
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	switch input["ip"].(type) {
	case nil:
		if create {
			errs.add("ip", "The ip field is required.")
		}
	case string:
	default:
		errs.add("ip", "The ip field must be a string.")
	}
	switch port := input["port"].(type) {
	case nil:
	case float64:
		if port != float64(int64(port)) {
			errs.add("port", "The port field must be an integer.")
		} else if port < 1 || port > 65535 {
			errs.add("port", "The port field must be between 1 and 65535.")
		}
	default:
		errs.add("port", "The port field must be an integer.")
	}
	if key, ok := input["private_key_uuid"].(string); create && (!ok || key == "") {
		errs.add("private_key_uuid", "The private key uuid field is required.")
	}
	if user, ok := input["user"].(string); ok && !emulatorServerUserPattern.MatchString(user) {
		errs.add("user", "The user may only contain letters, numbers, dots, underscores and hyphens.")
	}
	if role, ok := input["server_role"].(string); ok && role != "deployment" && role != "build" && role != "both" {
		errs.add("server_role", "The selected server role is invalid.")
	}
	allowed := []string{"name", "description", "ip", "port", "user", "private_key_uuid", "server_role", "is_build_server", "instant_validate", "proxy_type"}
	if create {
		allowed = append(allowed, "ssh_host_key")
	} else {
		allowed = append(allowed, "concurrent_builds", "dynamic_timeout", "deployment_queue_limit", "server_disk_usage_notification_threshold",
			"server_disk_usage_check_frequency", "server_disk_usage_notification_interval_hours", "connection_timeout", "is_terminal_enabled",
			"wildcard_domain", "public_ipv4", "public_ipv6", "server_timezone", "backup_compression_cpu_percentage")
	}
	errs.checkAllowed(input, allowed...)
	return !errs.reject(w)
}

// validProxyType reports whether the proxy type is one of ProxyTypes (any case).
func validProxyType(proxyType string) bool {
	switch strings.ToUpper(proxyType) {
	case "NONE", "TRAEFIK", "NGINX", "CADDY":
		return true
	}
	return false
}

// sshEndpointInUse copies Server::sshEndpointInUse().
func (f *coolifyEmulator) sshEndpointInUse(ip string, port int64, exceptUUID string) bool {
	for _, srv := range f.servers {
		if srv.IP == normalizeServerIP(ip) && srv.Port == port && srv.UUID != exceptUUID {
			return true
		}
	}
	return false
}

func (f *coolifyEmulator) hasBuildServer(exceptUUID string) bool {
	for _, srv := range f.servers {
		if srv.ServerRole == "build" && srv.UUID != exceptUUID {
			return true
		}
	}
	return false
}

func (f *coolifyEmulator) createServer(w http.ResponseWriter, r *http.Request, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateServer(w, input, true) {
		return
	}
	name := stringOrEmpty(input["name"])
	if name == "" {
		name = "emulated-" + emulatorUUID()[:8] // generate_random_name()
	}
	user := stringOrEmpty(input["user"])
	if user == "" {
		user = "root"
	}
	port := int64(22)
	if p, ok := input["port"].(float64); ok {
		port = int64(p)
	}
	role := "both"
	if v := stringOrEmpty(input["server_role"]); v != "" {
		role = v
	}
	if role == "deployment" && !f.hasBuildServer("") {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"server_role": {"Add a usable build server before you set this server to deployments only."}}})
		return
	}
	proxyType := "TRAEFIK"
	if v := stringOrEmpty(input["proxy_type"]); v != "" {
		if !validProxyType(v) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Invalid proxy type."})
			return
		}
		proxyType = strings.ToUpper(v)
	}
	keyUUID := stringOrEmpty(input["private_key_uuid"])
	if _, ok := f.privateKeys[keyUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private key not found."})
		return
	}
	ip := stringOrEmpty(input["ip"])
	if f.sshEndpointInUse(ip, port, "") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "A server with this IP/Domain and SSH port is already in use."})
		return
	}
	validate, _ := input["instant_validate"].(bool)
	f.nextID++
	srv := &emulatedServer{
		ID: f.nextID, UUID: emulatorUUID(), Name: name, Description: stringOrNil(input["description"]),
		IP: normalizeServerIP(ip), Port: port, User: user, PrivateKeyUUID: keyUUID,
		ProxyType: proxyType, ServerRole: role, IsReachable: validate, IsUsable: validate,
	}
	f.servers[srv.UUID] = srv
	f.justCreated = srv.UUID
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": srv.UUID})
}

func (f *coolifyEmulator) getServer(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	srv, ok := f.servers[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	writeJSON(w, http.StatusOK, f.serverJSON(srv))
}

func (f *coolifyEmulator) listServers(w http.ResponseWriter) {
	list := []map[string]any{}
	for _, srv := range f.servers {
		list = append(list, f.serverJSON(srv))
	}
	writeJSON(w, http.StatusOK, list)
}

func (f *coolifyEmulator) serverJSON(srv *emulatedServer) map[string]any {
	privateKeyID := 0
	if key, ok := f.privateKeys[srv.PrivateKeyUUID]; ok {
		privateKeyID = key.ID
	}
	return map[string]any{
		"uuid": srv.UUID, "name": srv.Name, "description": srv.Description, "ip": srv.IP, "port": srv.Port,
		"user": srv.User, "private_key_id": privateKeyID, "team_id": 0,
		"proxy": map[string]any{"type": srv.ProxyType, "status": "exited"},
		"settings": map[string]any{
			"server_role": srv.ServerRole, "is_build_server": srv.ServerRole == "build",
			"is_reachable": srv.IsReachable, "is_usable": srv.IsUsable,
		},
	}
}

func (f *coolifyEmulator) updateServer(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok || !validateServer(w, input, false) {
		return
	}
	srv, ok := f.servers[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	ip, port := srv.IP, srv.Port
	if v := stringOrEmpty(input["ip"]); v != "" {
		ip = v
	}
	if v, ok := input["port"].(float64); ok {
		port = int64(v)
	}
	if (normalizeServerIP(ip) != srv.IP || port != srv.Port) && f.sshEndpointInUse(ip, port, srv.UUID) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "A server with this IP/Domain and SSH port is already in use."})
		return
	}
	proxyType := stringOrEmpty(input["proxy_type"])
	if proxyType != "" && !validProxyType(proxyType) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Invalid proxy type."})
		return
	}
	keyUUID := srv.PrivateKeyUUID
	if v := stringOrEmpty(input["private_key_uuid"]); v != "" {
		if _, ok := f.privateKeys[v]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private key not found."})
			return
		}
		keyUUID = v
	}
	role := stringOrEmpty(input["server_role"])
	if role == "deployment" && !f.hasBuildServer(srv.UUID) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"server_role": {"Add a usable build server before you set this server to deployments only."}}})
		return
	}
	proxyChanged := proxyType != "" && !strings.EqualFold(proxyType, srv.ProxyType)
	if proxyChanged && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. " +
			"Changing the proxy type starts the new proxy on the server, so it needs a token with the deploy permission."})
		return
	}
	// $server->update($request->only(['name', 'description', 'ip', 'port', 'user'])) only
	// touches sent keys.
	if v, sent := input["name"]; sent {
		srv.Name = stringOrEmpty(v)
	}
	if v, sent := input["description"]; sent {
		srv.Description = stringOrNil(v)
	}
	if v, sent := input["user"]; sent {
		srv.User = stringOrEmpty(v)
	}
	srv.IP, srv.Port, srv.PrivateKeyUUID = normalizeServerIP(ip), port, keyUUID
	if role != "" {
		srv.ServerRole = role
	}
	if proxyChanged {
		srv.ProxyType = strings.ToUpper(proxyType)
	}
	if validate, _ := input["instant_validate"].(bool); validate {
		srv.IsReachable, srv.IsUsable = true, true
	}
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": srv.UUID})
}

func (f *coolifyEmulator) deleteServer(w http.ResponseWriter, uuid string) {
	// An emulated server never has resources, so delete never answers 400.
	if _, ok := f.servers[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	delete(f.servers, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Server deleted."})
}

// addLocalhostServer adds the server that Coolify runs on, as ProductionSeeder creates it: id 0,
// validated, with the destination "localhost-coolify" (network coolify).
func (f *coolifyEmulator) addLocalhostServer() *emulatedServer {
	f.mu.Lock()
	defer f.mu.Unlock()
	srv := &emulatedServer{
		UUID: emulatorUUID(), Name: "localhost", IP: "host.docker.internal", Port: 22, User: "root",
		ProxyType: "TRAEFIK", ServerRole: "both", IsReachable: true, IsUsable: true,
	}
	f.servers[srv.UUID] = srv
	d := &emulatedDestination{UUID: emulatorUUID(), Name: "localhost-coolify", Network: "coolify", ServerUUID: srv.UUID}
	f.destinations[d.UUID] = d
	return srv
}

// Destinations copy create, show, update and delete of
// app/Http/Controllers/Api/DestinationsController.php. Every emulated server has the Docker
// networks bridge, host, none and coolify; a destination does not create its network. Swarm
// servers and destinations with resources do not exist in the emulator.

var emulatorDockerNetworks = []string{"bridge", "host", "none", "coolify"}

func destinationJSON(d *emulatedDestination) map[string]any {
	return map[string]any{"uuid": d.UUID, "name": d.Name, "network": d.Network, "type": "standalone", "server_uuid": d.ServerUUID}
}

// destinationName checks the name rule of create (nullable) and update (required).
func destinationName(errs validationErrors, input map[string]any, required bool) {
	switch name := input["name"].(type) {
	case nil:
		if required {
			errs.add("name", "The name field is required.")
		}
	case string:
		if utf8.RuneCountInString(name) > 255 {
			errs.add("name", "The name field must not be greater than 255 characters.")
		}
	default:
		errs.add("name", "The name field must be a string.")
	}
}

func (f *coolifyEmulator) createDestination(w http.ResponseWriter, r *http.Request, serverUUID string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	srv, ok := f.servers[serverUUID]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No query results for model [App\\Models\\Server]."})
		return
	}
	errs := validationErrors{}
	destinationName(errs, input, false)
	network, isString := input["network"].(string)
	switch {
	case input["network"] == nil:
		errs.add("network", "The network field is required.")
	case !isString:
		errs.add("network", "The network field must be a string.")
	case !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`).MatchString(network) || len(network) > 255:
		errs.add("network", "The network field format is invalid.")
	}
	if t, ok := input["type"].(string); ok && t != "standalone" && t != "swarm" {
		errs.add("type", "The selected type is invalid.")
	}
	errs.checkAllowed(input, "name", "network", "type")
	if errs.reject(w) {
		return
	}
	if slices.Contains([]string{"bridge", "host", "none"}, strings.ToLower(network)) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"network": {"The network name is reserved by Docker. Use a different name."}}})
		return
	}
	if t, ok := input["type"].(string); ok && t != "standalone" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Destination type must be standalone for this server."})
		return
	}
	name := stringOrEmpty(input["name"])
	if name == "" {
		name = srv.Name + "-" + network
	}
	for _, d := range f.destinations {
		if d.ServerUUID == srv.UUID && d.Network == network {
			writeJSON(w, http.StatusConflict, map[string]any{"message": "A destination with this network already exists on the server."})
			return
		}
	}
	if !srv.IsReachable || !srv.IsUsable {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server is not functional."})
		return
	}
	if slices.Contains(emulatorDockerNetworks, network) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"network": {"A Docker network with this name already exists on the server. Use a new network name."}}})
		return
	}
	d := &emulatedDestination{UUID: emulatorUUID(), Name: name, Network: network, ServerUUID: srv.UUID}
	f.destinations[d.UUID] = d
	writeJSON(w, http.StatusCreated, destinationJSON(d))
}

func (f *coolifyEmulator) findDestination(w http.ResponseWriter, uuid string) *emulatedDestination {
	d, ok := f.destinations[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No query results for model [App\\Models\\SwarmDocker]."})
	}
	return d
}

func (f *coolifyEmulator) getDestination(w http.ResponseWriter, uuid string) {
	if d := f.findDestination(w, uuid); d != nil {
		writeJSON(w, http.StatusOK, destinationJSON(d))
	}
}

func (f *coolifyEmulator) updateDestination(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	destinationName(errs, input, true)
	errs.checkAllowed(input, "name")
	if errs.reject(w) {
		return
	}
	d := f.findDestination(w, uuid)
	if d == nil {
		return
	}
	d.Name = stringOrEmpty(input["name"])
	writeJSON(w, http.StatusOK, destinationJSON(d))
}

func (f *coolifyEmulator) listServerDestinations(w http.ResponseWriter, serverUUID string) {
	if _, ok := f.servers[serverUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "No query results for model [App\\Models\\Server]."})
		return
	}
	list := []map[string]any{}
	for _, d := range f.destinations {
		if d.ServerUUID == serverUUID {
			list = append(list, destinationJSON(d))
		}
	}
	writeJSON(w, http.StatusOK, list)
}

func (f *coolifyEmulator) deleteDestination(w http.ResponseWriter, uuid string) {
	if d := f.findDestination(w, uuid); d != nil {
		delete(f.destinations, uuid)
		writeJSON(w, http.StatusOK, map[string]any{"message": "Deleted."})
	}
}

// Applications copy create_application (dockerimage and public variants), application_by_uuid,
// update_by_uuid and delete_by_uuid of app/Http/Controllers/Api/ApplicationsController.php and
// the saving hook of app/Models/Application.php, for the fields the provider sends. Nothing is
// deployed. The defaults of the health check and the limits are Coolify's column defaults.

var (
	emulatorApplicationSharedFields = []string{
		"name", "description", "domains", "ports_exposes", "instant_deploy",
		"health_check_enabled", "health_check_path", "health_check_port", "health_check_host", "health_check_method",
		"health_check_return_code", "health_check_scheme", "health_check_interval", "health_check_timeout",
		"health_check_retries", "health_check_start_period",
		"limits_memory", "limits_memory_swap", "limits_memory_swappiness", "limits_memory_reservation",
		"limits_cpus", "limits_cpuset", "limits_cpu_shares",
	}
	emulatorBuildPacks = []string{"nixpacks", "railpack", "static", "dockerfile", "dockercompose"}
)

// normalizeApplicationDomains copies normalizeApplicationDomains and DomainPortOverrides::normalize:
// scheme and host in lower case, the port removed, duplicates removed.
func normalizeApplicationDomains(domains string) any {
	var out []string
	seen := map[string]bool{}
	for _, d := range strings.Split(domains, ",") {
		u, err := url.Parse(strings.TrimSpace(d))
		if err != nil || u.Host == "" {
			continue
		}
		normalized := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Hostname()) + u.EscapedPath()
		if !seen[normalized] {
			seen[normalized] = true
			out = append(out, normalized)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return strings.Join(out, ",")
}

func (f *coolifyEmulator) createApplication(w http.ResponseWriter, r *http.Request, variant string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	if deploy, _ := input["instant_deploy"].(bool); deploy && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
		return
	}
	allowed := append([]string{"project_uuid", "environment_name", "environment_uuid", "server_uuid", "destination_uuid"}, emulatorApplicationSharedFields...)
	switch variant {
	case "dockerimage":
		allowed = append(allowed, "docker_registry_image_name", "docker_registry_image_tag")
	case "dockerfile":
		allowed = append(allowed, "dockerfile")
	case "private-deploy-key":
		allowed = append(allowed, "git_repository", "git_branch", "build_pack", "private_key_uuid")
	default:
		allowed = append(allowed, "git_repository", "git_branch", "build_pack")
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	for _, field := range []string{"project_uuid", "server_uuid"} {
		if stringOrEmpty(input[field]) == "" {
			errs.add(field, "The "+strings.ReplaceAll(field, "_", " ")+" field is required.")
		}
	}
	errs.checkAllowed(input, allowed...)
	if errs.reject(w) {
		return
	}
	envUUID := stringOrEmpty(input["environment_uuid"])
	if envUUID == "" && stringOrEmpty(input["environment_name"]) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You need to provide at least one of environment_name or environment_uuid."})
		return
	}
	projectUUID := stringOrEmpty(input["project_uuid"])
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	var env *emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID && (e.Name == stringOrEmpty(input["environment_name"]) || e.UUID == envUUID) {
			env = e
		}
	}
	if env == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Environment not found."})
		return
	}
	srv, ok := f.servers[stringOrEmpty(input["server_uuid"])]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	var destinations []*emulatedDestination
	for _, d := range f.destinations {
		if d.ServerUUID == srv.UUID {
			destinations = append(destinations, d)
		}
	}
	destUUID, hasDest := input["destination_uuid"].(string)
	switch {
	case len(destinations) == 0:
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server has no destinations."})
		return
	case len(destinations) > 1 && !hasDest:
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server has multiple destinations and you do not set destination_uuid."})
		return
	}
	destination := destinations[0] // with one destination, destination_uuid is ignored
	if len(destinations) > 1 {
		destination = nil
		for _, d := range destinations {
			if d.UUID == destUUID {
				destination = d
			}
		}
		if destination == nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"destination_uuid": "Provided destination_uuid does not belong to the specified server."}})
			return
		}
	}
	if ports, ok := input["ports_exposes"].(string); ok && !regexp.MustCompile(`^(\d+)(,\d+)*$`).MatchString(ports) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string][]string{"ports_exposes": {"The ports exposes field format is invalid."}}})
		return
	}

	uuid := emulatorUUID()
	app := map[string]any{
		"description": stringOrNil(input["description"]), "ports_exposes": "80",
		"health_check_enabled": false, "health_check_path": "/", "health_check_port": nil, "health_check_host": "localhost",
		"health_check_method": "GET", "health_check_return_code": 200, "health_check_scheme": "http", "health_check_interval": 5,
		"health_check_timeout": 5, "health_check_retries": 10, "health_check_start_period": 5,
		"limits_memory": "0", "limits_memory_swap": "0", "limits_memory_swappiness": 60, "limits_memory_reservation": "0",
		"limits_cpus": "0", "limits_cpuset": nil, "limits_cpu_shares": 1024,
	}
	switch variant {
	case "dockerfile":
		dockerfile, err := base64.StdEncoding.DecodeString(stringOrEmpty(input["dockerfile"]))
		if err != nil || len(dockerfile) == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"dockerfile": "The dockerfile should be base64 encoded."}})
			return
		}
		// get_port_from_dockerfile: the first EXPOSE, else 80; ports_exposes from the request is not used.
		port := "80"
		if m := regexp.MustCompile(`(?m)^\s*EXPOSE\s+(\d+)`).FindSubmatch(dockerfile); m != nil {
			port = string(m[1])
		}
		delete(input, "ports_exposes")
		app["ports_exposes"], app["build_pack"], app["dockerfile"] = port, "dockerfile", string(dockerfile)
		app["git_repository"], app["git_branch"] = "coollabsio/coolify", "main"
		app["docker_registry_image_name"], app["docker_registry_image_tag"] = nil, nil
		app["name"] = "dockerfile-" + uuid
	case "private-deploy-key":
		repository, branch, buildPack := stringOrEmpty(input["git_repository"]), stringOrEmpty(input["git_branch"]), stringOrEmpty(input["build_pack"])
		if repository == "" || branch == "" || !slices.Contains(emulatorBuildPacks, buildPack) || stringOrEmpty(input["private_key_uuid"]) == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"git_repository": {"The git repository, git branch, build pack and private key uuid fields are required."}}})
			return
		}
		if _, ok := f.privateKeys[stringOrEmpty(input["private_key_uuid"])]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
			return
		}
		app["build_pack"], app["git_repository"], app["git_branch"] = buildPack, repository, branch
		app["docker_registry_image_name"], app["docker_registry_image_tag"] = nil, nil
		app["private_key_uuid"] = input["private_key_uuid"] // kept for "in use"; hidden in GET
		app["name"] = strings.ReplaceAll(repository, "/", "-") + ":" + branch
	case "dockerimage":
		image := stringOrEmpty(input["docker_registry_image_name"])
		if image == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"docker_registry_image_name": {"The docker registry image name field is required."}}})
			return
		}
		tag := stringOrEmpty(input["docker_registry_image_tag"])
		if tag == "" {
			tag = "latest" // DockerImageParser
		}
		app["build_pack"], app["docker_registry_image_name"], app["docker_registry_image_tag"] = "dockerimage", image, tag
		app["git_repository"], app["git_branch"] = "coollabsio/coolify", "main"
		app["name"] = "docker-image-" + uuid
	default:
		repository, branch, buildPack := stringOrEmpty(input["git_repository"]), stringOrEmpty(input["git_branch"]), stringOrEmpty(input["build_pack"])
		if repository == "" || branch == "" || !slices.Contains(emulatorBuildPacks, buildPack) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string][]string{"git_repository": {"The git repository, git branch and build pack fields are required."}}})
			return
		}
		if buildPack == "dockercompose" && input["domains"] != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"domains": "The domains field cannot be used for dockercompose applications. Use docker_compose_domains instead to set domains for individual services."}})
			return
		}
		if u, err := url.Parse(repository); err == nil && u.Host == "github.com" {
			segments := strings.Split(strings.Trim(u.Path, "/"), "/")
			repository = segments[0] + "/" + segments[1]
		}
		app["build_pack"], app["git_repository"], app["git_branch"] = buildPack, repository, branch
		app["docker_registry_image_name"], app["docker_registry_image_tag"] = nil, nil
		app["name"] = strings.ReplaceAll(repository, "/", "-") + ":" + branch // generate_application_name
	}
	for _, field := range emulatorApplicationSharedFields {
		if v, sent := input[field]; sent && v != nil && field != "instant_deploy" && field != "domains" && field != "private_key_uuid" {
			app[field] = v
		}
	}
	app["fqdn"] = nil
	if domains, ok := input["domains"].(string); ok {
		app["fqdn"] = normalizeApplicationDomains(domains)
	}
	if app["fqdn"] == nil && app["build_pack"] != "dockercompose" {
		app["fqdn"] = "http://" + uuid + ".127.0.0.1.sslip.io" // autogenerate_domain
	}
	f.applications[uuid] = &emulatedApplication{Fields: app, UUID: uuid, EnvironmentUUID: env.UUID, DestinationUUID: destination.UUID}
	f.justCreated = uuid
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": uuid, "domains": app["fqdn"]})
}

func (f *coolifyEmulator) getApplication(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	a, ok := f.applications[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	out := map[string]any{"uuid": a.UUID, "environment_id": 1, "destination_id": 1, "destination_type": "App\\Models\\StandaloneDocker"}
	for k, v := range a.Fields {
		// Hidden from tokens without read:sensitive (Application::$hidden, removeSensitiveData).
		if k != "dockerfile" && k != "private_key_uuid" {
			out[k] = v
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (f *coolifyEmulator) updateApplication(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	errs.checkAllowed(input, append([]string{"git_repository", "git_branch", "build_pack", "docker_registry_image_name", "docker_registry_image_tag", "dockerfile"},
		emulatorApplicationSharedFields...)...)
	if errs.reject(w) {
		return
	}
	a, ok := f.applications[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	if v, sent := input["dockerfile"]; sent {
		dockerfile, err := base64.StdEncoding.DecodeString(stringOrEmpty(v))
		if a.Fields["dockerfile"] == nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"dockerfile": "The dockerfile can only be updated for applications created from a Dockerfile."}})
			return
		}
		if err != nil || len(dockerfile) == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
				"errors": map[string]any{"dockerfile": "The dockerfile should be base64 encoded."}})
			return
		}
		input["dockerfile"] = string(dockerfile)
	}
	// Unlike create, update stores a github.com URL as sent.
	for k, v := range input {
		switch k {
		case "domains":
			a.Fields["fqdn"] = normalizeApplicationDomains(stringOrEmpty(v))
		case "instant_deploy":
		default:
			a.Fields[k] = v
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"uuid": a.UUID})
}

func (f *coolifyEmulator) deleteApplication(w http.ResponseWriter, uuid string) {
	if _, ok := f.applications[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Application not found."})
		return
	}
	delete(f.applications, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Application deletion request queued."})
}

// Databases copy create_database (PostgreSQL and Redis), database_by_uuid, update_by_uuid and
// delete_by_uuid of app/Http/Controllers/Api/DatabasesController.php and the create helpers of
// bootstrap/helpers/databases.php. Nothing is started.

var (
	emulatorDatabaseSharedFields = []string{"name", "description", "image", "public_port", "public_port_timeout", "is_public", "instant_deploy",
		"limits_memory", "limits_memory_swap", "limits_memory_swappiness", "limits_memory_reservation", "limits_cpus", "limits_cpuset", "limits_cpu_shares"}
	emulatorDatabaseTypeFields = map[string][]string{
		"postgresql": {"postgres_user", "postgres_password", "postgres_db", "postgres_initdb_args", "postgres_host_auth_method", "postgres_conf"},
		"redis":      {"redis_password", "redis_conf"},
	}
	// Hidden from tokens without read:sensitive; the conf files are base64 in requests.
	emulatorDatabaseHidden = []string{"postgres_password", "postgres_conf", "redis_password", "redis_conf"}
)

func (f *coolifyEmulator) publicPortUsed(serverUUID string, port any, exceptUUID string) bool {
	for _, d := range f.databases {
		if d.ServerUUID == serverUUID && d.UUID != exceptUUID && d.Fields["is_public"] == true && fmt.Sprint(d.Fields["public_port"]) == fmt.Sprint(port) {
			return true
		}
	}
	return false
}

// storeDatabaseInput copies the sent fields: hidden ones apart, conf files decoded. It writes a
// 422 and reports false for a conf file that is not base64.
func storeDatabaseInput(w http.ResponseWriter, d *emulatedDatabase, input map[string]any) bool {
	for k, v := range input {
		switch {
		case k == "instant_deploy" || k == "project_uuid" || k == "environment_uuid" || k == "environment_name" || k == "server_uuid" || k == "destination_uuid":
		case strings.HasSuffix(k, "_conf"):
			decoded, err := base64.StdEncoding.DecodeString(stringOrEmpty(v))
			if err != nil {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
					"errors": map[string]any{k: "The " + k + " should be base64 encoded."}})
				return false
			}
			d.Hidden[k] = string(decoded)
		case slices.Contains(emulatorDatabaseHidden, k):
			d.Hidden[k] = v
		default:
			d.Fields[k] = v
		}
	}
	return true
}

func (f *coolifyEmulator) createDatabase(w http.ResponseWriter, r *http.Request, dbType string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	if deploy, _ := input["instant_deploy"].(bool); deploy && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy"})
		return
	}
	if stringOrEmpty(input["environment_uuid"]) == "" && stringOrEmpty(input["environment_name"]) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You need to provide at least one of environment_name or environment_uuid."})
		return
	}
	if public, _ := input["is_public"].(bool); public && input["public_port"] == nil {
		input["is_public"] = false
	}
	projectUUID := stringOrEmpty(input["project_uuid"])
	if _, ok := f.projects[projectUUID]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Project not found."})
		return
	}
	var env *emulatedEnvironment
	for _, e := range f.environments {
		if e.ProjectUUID == projectUUID && (e.Name == stringOrEmpty(input["environment_name"]) || e.UUID == stringOrEmpty(input["environment_uuid"])) {
			env = e
		}
	}
	if env == nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "You need to provide a valid environment_name or environment_uuid."})
		return
	}
	srv, ok := f.servers[stringOrEmpty(input["server_uuid"])]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Server not found."})
		return
	}
	var destinations int
	for _, d := range f.destinations {
		if d.ServerUUID == srv.UUID {
			destinations++
		}
	}
	if _, has := input["destination_uuid"]; destinations > 1 && !has {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Server has multiple destinations and you do not set destination_uuid."})
		return
	}
	if public, _ := input["is_public"].(bool); public && f.publicPortUsed(srv.UUID, input["public_port"], "") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Public port already used by another database."})
		return
	}
	if port, ok := input["public_port"].(float64); ok && (port < 1024 || port > 65535) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation failed.",
			"errors": map[string]any{"public_port": "The public port should be between 1024 and 65535."}})
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, false)
	errs.checkAllowed(input, append(append([]string{"project_uuid", "environment_name", "environment_uuid", "server_uuid", "destination_uuid", "tags"},
		emulatorDatabaseSharedFields...), emulatorDatabaseTypeFields[dbType]...)...)
	if errs.reject(w) {
		return
	}

	uuid := emulatorUUID()
	d := &emulatedDatabase{UUID: uuid, Type: dbType, ServerUUID: srv.UUID, Hidden: map[string]any{}, Fields: map[string]any{
		"description": nil, "is_public": false, "public_port": nil,
		"limits_memory": "0", "limits_memory_swap": "0", "limits_memory_swappiness": 60, "limits_memory_reservation": "0",
		"limits_cpus": "0", "limits_cpuset": nil, "limits_cpu_shares": 1024,
	}}
	if dbType == "postgresql" {
		d.Fields["name"], d.Fields["image"] = "postgresql-database-"+uuid, "postgres:18-alpine"
		d.Fields["postgres_user"], d.Fields["postgres_db"] = "postgres", "postgres"
		d.Fields["postgres_initdb_args"], d.Fields["postgres_host_auth_method"] = nil, nil
		d.Hidden["postgres_password"] = "random"
	} else {
		d.Fields["name"], d.Fields["image"] = "redis-database-"+uuid, "redis:7.2"
		d.Hidden["redis_password"] = "random"
	}
	if !storeDatabaseInput(w, d, input) {
		return
	}
	f.databases[uuid] = d
	f.justCreated = uuid
	writeJSON(w, http.StatusCreated, map[string]any{"uuid": uuid})
}

func (f *coolifyEmulator) getDatabase(w http.ResponseWriter, uuid string) {
	if f.failingReadBack(w, uuid) {
		return
	}
	d, ok := f.databases[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	out := map[string]any{"uuid": d.UUID, "database_type": "standalone-" + d.Type, "environment_id": 1, "destination_id": 1}
	for k, v := range d.Fields {
		out[k] = v
	}
	writeJSON(w, http.StatusOK, out)
}

func (f *coolifyEmulator) updateDatabase(w http.ResponseWriter, r *http.Request, uuid string, body []byte) {
	input, ok := readInput(w, r, body)
	if !ok {
		return
	}
	d, ok := f.databases[uuid]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	errs := validationErrors{}
	errs.checkNameDescription(input, false, true)
	errs.checkAllowed(input, append(append([]string{"health_check_enabled", "health_check_interval", "health_check_timeout",
		"health_check_retries", "health_check_start_period"}, emulatorDatabaseSharedFields...), emulatorDatabaseTypeFields[d.Type]...)...)
	if errs.reject(w) {
		return
	}
	if public, sent := input["is_public"].(bool); sent && public != d.Fields["is_public"] && !f.deployAbility {
		writeJSON(w, http.StatusForbidden, map[string]any{"message": "Missing required permissions: deploy. Making a database public or private " +
			"starts or stops its proxy on the server, so it needs a token with the deploy permission."})
		return
	}
	if public, _ := input["is_public"].(bool); public && input["public_port"] != nil && f.publicPortUsed(d.ServerUUID, input["public_port"], d.UUID) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"message": "Public port already used by another database."})
		return
	}
	if storeDatabaseInput(w, d, input) {
		writeJSON(w, http.StatusOK, map[string]any{"message": "Database updated."})
	}
}

func (f *coolifyEmulator) deleteDatabase(w http.ResponseWriter, uuid string) {
	if _, ok := f.databases[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Database not found."})
		return
	}
	delete(f.databases, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Database deletion request queued."})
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
