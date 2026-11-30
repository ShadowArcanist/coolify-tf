package provider

import (
	"bytes"
	"crypto/dsa" //nolint:staticcheck // Coolify refuses DSA keys; the emulator must detect them.
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

	mu          sync.Mutex
	nextID      int
	projects    map[string]*emulatedProject
	privateKeys map[string]*emulatedPrivateKey
	requests    []emulatedRequest
}

type emulatedProject struct {
	ID          int
	UUID        string
	Name        string
	Description *string // null when missing (v4.7; v4.4 stored "")
	CreatedAt   string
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
	f := &coolifyEmulator{t: t, token: "emulator-token", projects: map[string]*emulatedProject{}, privateKeys: map[string]*emulatedPrivateKey{}}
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
	if uuid, ok := strings.CutPrefix(path, "/security/keys/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getPrivateKey, f.updatePrivateKey, f.deletePrivateKey)
		return
	}
	switch {
	case path == "/projects" && r.Method == http.MethodPost:
		f.createProject(w, r, body)
	case path == "/security/keys" && r.Method == http.MethodPost:
		f.createPrivateKey(w, r, body)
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
	// private_key is hidden: the emulator token has no read:sensitive ability.
	writeJSON(w, http.StatusOK, map[string]any{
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
	})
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
	// No server, application or git integration uses a key in the emulator, so isInUse() is false.
	if _, ok := f.privateKeys[uuid]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"message": "Private Key not found."})
		return
	}
	delete(f.privateKeys, uuid)
	writeJSON(w, http.StatusOK, map[string]any{"message": "Private Key deleted."})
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
