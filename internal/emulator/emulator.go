// Package emulator is an in-memory Coolify API (v4.7.10) for the provider's tests. Only tests
// import it.
package emulator

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/coollabsio/terraform-provider-coolify/internal/client"
)

// Emulator is the Coolify emulator: an in-memory Coolify API for the emulator tests
// (TestProject_*, TestPrivateKey_*). It behaves like Coolify v4.7.10 for the endpoints the
// provider uses (app/Http/Controllers/Api/ProjectController.php and SecurityController.php,
// bootstrap/helpers/api.php,
// app/Support/ValidationPatterns.php): status codes, answer shapes, 422 for
// unknown fields, Laravel's TrimStrings/ConvertEmptyStringsToNull input
// handling and null for a missing description.
//
// New points COOLIFY_ENDPOINT/COOLIFY_TOKEN at it, so the same
// test cases run against the emulator and against a real instance.
//
// At the end of the test it fails if any request was rejected (4xx/5xx other
// than 404 on GET/DELETE) or did not carry the expected headers: the "API accepts every
// request" check of the resource contract.
type Emulator struct {
	t     *testing.T
	token string

	// version is the Coolify version that GET /version answers (SetVersion); client.TestedVersion
	// when empty.
	version string

	// ExpectRejections lets a test that provokes an API error skip the accepted check.
	ExpectRejections bool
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
	services     map[string]*emulatedService
	envs         map[string][]*emulatedEnv // by list (e.g. applications/<uuid>, /team)
	tags         map[string]*emulatedTag   // by uuid
	taggings     map[string][]string       // tag uuids by application, database or service uuid
	s3Storages   map[string]*emulatedS3Storage
	gitApps      map[string]map[int64]*emulatedGitApp // by kind (github, gitlab, gitea) and id
	gitAppIDs    map[string]int64                     // last id per kind
	storages     map[string][]*emulatedStorage        // by parent (e.g. applications/<uuid>)
	// deployAbility gives the token the deploy permission. Off, like the CI token.
	deployAbility bool
	requests      []emulatedRequest

	scheduledTasks map[string][]*emulatedScheduledTask // by parent (e.g. applications/<uuid>)

	cloudTokens        map[string]*emulatedCloudToken // by uuid
	cloudInitScripts   map[string]*emulatedCloudInitScript
	databaseBackups    map[string][]*emulatedDatabaseBackup // by database uuid
	backupDeletes      map[string]bool                      // delete_s3 of each deleted database backup, by backup uuid
	integrationTokens  map[string]*emulatedIntegrationToken
	integrationSecrets map[string][]string // secrets that the providers accept, with their Cloudflare zones
	publicAddresses    []string            // public IPs of every server, for DNS records
	dnsRecords         map[string]*emulatedDNSRecord
	cloudflareRecords  map[string][]*emulatedCloudflareRecord // by hostname

	vaultNamespaces []string // namespaces of the Vault server (AddVaultNamespaces)

	settings     map[string]*emulatedSettings // by path, e.g. /notifications/discord
	settingsData map[string]map[string]any    // the stored rows, by path
	// writeSensitiveAbility gives the token the write:sensitive permission. Off, like the CI token.
	writeSensitiveAbility bool

	serverSettingValues  map[string]map[string]any    // the settings of each server, by server uuid
	registryLogins       map[string]map[string]string // username by server uuid and registry
	readSensitiveAbility bool                         // the token may read registry logins

	applicationDestinations map[string][]string // additional destination uuids by application uuid

	serviceContainers map[string]map[string]any // settings of the containers of services, by container uuid

	secretManagerLinks map[string]*emulatedSecretManagerLink // by parent, e.g. applications/<uuid>
	secretManagerKeys  map[string][]string                   // remote keys by token secret
	cloudServers       map[string]*emulatedCloudServer       // by server uuid; the server is in servers too
	cloudMachines      map[string][]any                      // ids of the machines at each cloud

	deployments          map[string]*emulatedDeployment // by deployment uuid
	deploymentOrder      []string                       // deployment uuids, oldest first
	deploymentEnd        string                         // final status of deployments ("" is finished)
	running              map[string]bool                // services and databases that run, by uuid
	acceptedS3Keys       []string                       // S3 storages with these keys validate
	operations           []string                       // what the actions did, see Operations
	applicationDeletes   map[string]url.Values          // the query options of each DELETE /applications/{uuid}, by uuid
	resourceEnvironments map[string]string              // environment uuid of each database and service
	deleteOptions        map[string]map[string]bool     // delete options of each deleted database and service

	githubInstallations map[int64]map[string][]string // branches by repository full name, by GitHub app id (AddGithubApp)

	hooks *Hooks // test functions at exact points of the request flow (hooks.go)

	serverValidation map[string]*emulatedServerValidation // the result of the last validation, by server uuid
	sshRefusal       func(ip string, port int64, privateKey string) string
	sshKeyRemovals   map[string]string // what a DELETE with remove_ssh_key did, by server uuid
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
	Method, Path, Query, Body string
	Status                    int
	Header                    http.Header
}

// DevkitRun is the DEVKIT_RUN value in emulator tests, so a test can tell that it runs against the
// emulator.
const DevkitRun = "emulator-run"

// New starts the emulator for the test and points the provider (COOLIFY_ENDPOINT, COOLIFY_TOKEN) at
// it.
func New(t *testing.T) *Emulator {
	t.Helper()
	f := &Emulator{t: t, token: "emulator-token", projects: map[string]*emulatedProject{},
		environments: map[string]*emulatedEnvironment{}, privateKeys: map[string]*emulatedPrivateKey{},
		servers: map[string]*emulatedServer{}, destinations: map[string]*emulatedDestination{},
		applications: map[string]*emulatedApplication{}, databases: map[string]*emulatedDatabase{},
		s3Storages: map[string]*emulatedS3Storage{}}
	f.hooks = NewHooks(t)
	srv := httptest.NewServer(f.hooks.Wrap(http.HandlerFunc(f.serve)))
	t.Setenv("COOLIFY_ENDPOINT", srv.URL+"/api/v1") // provider.EnvEndpoint (no import: the provider's tests use this package)
	t.Setenv("COOLIFY_TOKEN", f.token)
	t.Setenv("DEVKIT_RUN", DevkitRun)
	t.Cleanup(func() {
		srv.Close()
		f.checkRequests()
	})
	return f
}

// SetVersion makes the emulator answer GET /version with v, to test the version checks of items
// that need a newer Coolify. The routes stay those of client.TestedVersion.
func (f *Emulator) SetVersion(v string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version = v
}

// RequestBodies returns the bodies of the requests with this method and API path (e.g.
// "/s3-storages"), in order, to check the fields that the provider sends.
func (f *Emulator) RequestBodies(method, path string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var bodies []string
	for _, r := range f.requests {
		if r.Method == method && strings.TrimPrefix(r.Path, "/api/v1") == path {
			bodies = append(bodies, r.Body)
		}
	}
	return bodies
}

// FailNextReadBack answers 500 to the first GET of the next object that is created, to test a
// read-back that fails after a create worked.
func (f *Emulator) FailNextReadBack() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failReadAfterCreate = true
	f.justCreated = ""
}

// Count returns how many objects of a kind the emulator holds; the kinds are the cases below
// (GitHub and GitLab apps without the public ones).
func (f *Emulator) Count(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch kind {
	case "projects":
		return len(f.projects)
	case "environments":
		return len(f.environments)
	case "private keys":
		return len(f.privateKeys)
	case "servers":
		return len(f.servers)
	case "applications":
		return len(f.applications)
	case "databases":
		return len(f.databases)
	case "services":
		return len(f.services)
	case "s3 storages":
		return len(f.s3Storages)
	case "github apps":
		return f.countGitApps("github")
	case "gitlab apps":
		return f.countGitApps("gitlab")
	case "cloud tokens":
		return len(f.cloudTokens)
	case "cloud-init scripts":
		return len(f.cloudInitScripts)
	case "database backups":
		n := 0
		for _, backups := range f.databaseBackups {
			n += len(backups)
		}
		return n
	case "integration tokens":
		return len(f.integrationTokens)
	}
	f.t.Fatalf("emulator.Count: unknown kind %q", kind)
	return 0
}

func (f *Emulator) checkRequests() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 && !f.t.Skipped() { // a skipped test (e.g. an old Terraform) sends none
		f.t.Error("Coolify emulator received no requests")
	}
	for _, r := range f.requests {
		// 404 on GET/DELETE means "already gone" (Read after a delete, CheckDestroy,
		// and destroy without refresh after the project was deleted outside Terraform).
		gone := r.Status == http.StatusNotFound && (r.Method == http.MethodGet || r.Method == http.MethodDelete)
		rejected := r.Status >= 400 && !gone
		if rejected && !f.ExpectRejections {
			f.t.Errorf("API rejected %s %s with %d (body %s)", r.Method, r.Path, r.Status, r.Body)
		}
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "terraform-provider-coolify/") {
			f.t.Errorf("%s %s: User-Agent = %q, want terraform-provider-coolify/<version>", r.Method, r.Path, ua)
		}
		if got := r.Header.Get("X-Devkit-Run"); got != DevkitRun {
			f.t.Errorf("%s %s: X-Devkit-Run = %q, want %q", r.Method, r.Path, got, DevkitRun)
		}
	}
	f.checkSpec()
}

// checkSpec fails the test for each request that api/openapi.json does not have (spec.go), once per
// problem.
func (f *Emulator) checkSpec() {
	ops, err := loadSpec()
	if err != nil {
		f.t.Errorf("contract check: %v", err)
		return
	}
	seen := map[string]bool{}
	for _, r := range f.requests {
		for _, problem := range specProblems(ops, r.Method, strings.TrimPrefix(r.Path, "/api/v1"), r.Query, r.Body) {
			if !seen[problem] {
				seen[problem] = true
				f.t.Errorf("contract check: %s", problem)
			}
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

func (f *Emulator) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.route(rec, r, body)
	f.requests = append(f.requests, emulatedRequest{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: string(body), Status: rec.status, Header: r.Header.Clone(),
	})
}

func (f *Emulator) route(w http.ResponseWriter, r *http.Request, body []byte) {
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"message": "Unauthenticated."})
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	// Areas with their own route function. Each reports whether it handled the path; routeEnv
	// comes first (/projects/{uuid}/envs before the environment routes). Add a new area on its
	// own line.
	for _, route := range []func(http.ResponseWriter, *http.Request, string, []byte) bool{
		f.routeEnv,
		f.routeActions,
		f.routeScheduledTask,
		f.routeDatabaseBackup,
		f.routeStorage,
		f.routeDNS,
		f.routeTags,
		f.routeCloudServer,
		f.routeCloud,
		f.routeS3Storages,
		f.routeIntegrationTokens,
		f.routeGitApps,
		f.routeSettings,
		f.routeServerSetting,
		f.routeServerRegistries,
		f.routeApplicationDestinations,
		f.routeServiceContainers,
		f.routeSecretManager,
		f.routeApplications,
		f.routeMoveAndDelete,
		f.routeLookups,
	} {
		if route(w, r, path, body) {
			return
		}
	}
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
		if _, ok := emulatorDatabaseDefaults[uuid]; ok && r.Method == http.MethodPost {
			f.createDatabase(w, r, uuid, body)
			return
		}
		f.routeItem(w, r, uuid, body, f.getDatabase, f.updateDatabase, f.deleteDatabase)
		return
	}
	if uuid, ok := strings.CutPrefix(path, "/services/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getService, f.updateService, f.deleteService)
		return
	}
	if path == "/services" && r.Method == http.MethodPost {
		f.createService(w, r, body)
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
		f.routeItem(w, r, uuid, body, f.getServer, f.updateServer, func(w http.ResponseWriter, uuid string) { f.deleteServer(w, r, uuid) })
		return
	}
	if uuid, ok := strings.CutPrefix(path, "/security/keys/"); ok && !strings.Contains(uuid, "/") {
		f.routeItem(w, r, uuid, body, f.getPrivateKey, f.updatePrivateKey, f.deletePrivateKey)
		return
	}
	switch {
	case path == "/version" && r.Method == http.MethodGet:
		// OtherController::version() answers the version as plain text.
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		version := f.version
		if version == "" {
			version = client.TestedVersion
		}
		_, _ = w.Write([]byte(version))
	case path == "/projects" && r.Method == http.MethodPost:
		f.createProject(w, r, body)
	case path == "/projects" && r.Method == http.MethodGet:
		f.listProjects(w)
	case path == "/applications" && r.Method == http.MethodGet:
		f.listApplications(w)
	case path == "/databases" && r.Method == http.MethodGet:
		f.listDatabases(w)
	case path == "/services" && r.Method == http.MethodGet:
		f.listServices(w)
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
func (f *Emulator) routeItem(w http.ResponseWriter, r *http.Request, uuid string, body []byte,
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
func (f *Emulator) failingReadBack(w http.ResponseWriter, uuid string) bool {
	if !f.failReadAfterCreate || uuid != f.justCreated {
		return false
	}
	f.failReadAfterCreate = false
	writeJSON(w, http.StatusInternalServerError, map[string]any{"message": "Server Error"})
	return true
}

var (
	// ValidationPatterns::NAME_PATTERN and DESCRIPTION_PATTERN. PHP's /u sets PCRE2_UCP, so \s
	// matches Unicode white space (\v, U+0085, U+00A0, U+3000, ...), not only Go's [\t\n\f\r ].
	emulatorNamePattern        = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\v\p{Z}\x{85}\-_.@/&()#,:+]+$`)
	emulatorDescriptionPattern = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\v\p{Z}\x{85}\-_.,!?()'"+=*@/&]+$`)
)

// readInput copies validateIncomingRequest() and Laravel's global
// TrimStrings and ConvertEmptyStringsToNull middleware (for top-level fields only).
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
			input[k] = trimInputString(k, s)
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// sortedKeys returns the keys of m in order, so that lists answer in a stable order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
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

// phpEmpty reports whether PHP's `! $value` is true for a value of a JSON request: missing, null,
// false, 0, "" and also the string "0". Controllers that write `if (! $request->name)` replace
// "0" like an empty value.
func phpEmpty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == "" || v == "0"
	case bool:
		return !v
	case float64:
		return v == 0
	}
	return false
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
