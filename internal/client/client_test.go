package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, handler http.HandlerFunc, devkitRun string) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := New(Config{
		Endpoint:  srv.URL + "/api/v1/",
		Token:     "secret-token",
		UserAgent: "terraform-provider-coolify/test",
		DevkitRun: devkitRun,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestClient_requestHeadersAndBody(t *testing.T) {
	var got *http.Request
	var gotBody []byte
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"uuid":"abc123"}`))
	}, "run-42")

	uuid, err := c.CreateProject(t.Context(), CreateProjectRequest{Name: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	if uuid != "abc123" {
		t.Errorf("uuid = %q, want abc123", uuid)
	}
	checks := map[string][2]string{
		"method":        {got.Method, http.MethodPost},
		"path":          {got.URL.Path, "/api/v1/projects"},
		"Authorization": {got.Header.Get("Authorization"), "Bearer secret-token"},
		"Content-Type":  {got.Header.Get("Content-Type"), "application/json"},
		"Accept":        {got.Header.Get("Accept"), "application/json"},
		"User-Agent":    {got.Header.Get("User-Agent"), "terraform-provider-coolify/test"},
		DevkitRunHeader: {got.Header.Get(DevkitRunHeader), "run-42"},
		"body":          {string(gotBody), `{"name":"demo"}`},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
}

func TestClient_noDevkitHeaderByDefault(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header[DevkitRunHeader]; ok {
			t.Errorf("%s header sent although DevkitRun is empty", DevkitRunHeader)
		}
		_, _ = w.Write([]byte(`{"uuid":"x","name":"demo","description":""}`))
	}, "")
	if _, err := c.GetProject(t.Context(), "x"); err != nil {
		t.Fatal(err)
	}
}

func TestClient_updateSendsNullDescription(t *testing.T) {
	var gotBody []byte
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"uuid":"x","name":"demo","description":""}`))
	}, "")
	if err := c.UpdateProject(t.Context(), "x", UpdateProjectRequest{Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"demo","description":null}`; string(gotBody) != want {
		t.Errorf("body = %s, want %s", gotBody, want)
	}
}

func TestClient_notFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Project not found."}`))
	}, "")
	_, err := c.GetProject(t.Context(), "missing")
	if !IsNotFound(err) {
		t.Fatalf("IsNotFound(%v) = false, want true", err)
	}
	if want := "GET /projects/missing: HTTP 404: Project not found."; err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

// TestClient_notFoundOnlyFromCoolify: a 404 that is not Coolify's answer for a missing object
// is an error, not "deleted".
func TestClient_notFoundOnlyFromCoolify(t *testing.T) {
	for name, body := range map[string]string{
		"proxy page":    `<html><body>404 Not Found</body></html>`,
		"unknown route": `{"message":"The route api/v1/projects/x could not be found."}`,
		"empty":         ``,
	} {
		t.Run(name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(body))
			}, "")
			if _, err := c.GetProject(t.Context(), "x"); err == nil || IsNotFound(err) {
				t.Errorf("IsNotFound(%v) = true, want an error that is not \"not found\"", err)
			}
		})
	}
}

// TestClient_timeouts: a request stops at requestTimeout; a slow call (a cloud server create) gets
// slowRequestTimeout.
func TestClient_timeouts(t *testing.T) {
	oldNormal, oldSlow := requestTimeout, slowRequestTimeout
	requestTimeout, slowRequestTimeout = 50*time.Millisecond, 2*time.Second
	t.Cleanup(func() { requestTimeout, slowRequestTimeout = oldNormal, oldSlow })
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = w.Write([]byte(`{"uuid":"x"}`))
	}, "")
	if _, err := c.GetProject(t.Context(), "x"); err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("GetProject error = %v, want the deadline", err)
	}
	if _, err := c.CreateCloudServer(t.Context(), "hetzner", map[string]any{"name": "x"}); err != nil {
		t.Errorf("CreateCloudServer error = %v, want none (slow timeout)", err)
	}
}

func TestClient_answerTooLarge(t *testing.T) {
	old := maxResponseSize
	maxResponseSize = 10
	t.Cleanup(func() { maxResponseSize = old })
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"uuid":"0123456789"}`))
	}, "")
	if _, err := c.GetProject(t.Context(), "x"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("error = %v, want the size error", err)
	}
}

func TestClient_version(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/version" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = w.Write([]byte("4.7.10\n"))
	}, "")
	if v, err := c.Version(t.Context()); err != nil || v != "4.7.10" {
		t.Errorf("Version() = %q, %v, want 4.7.10", v, err)
	}
}

// TestTestedVersionMatchesSpec: TestedVersion is the tag of the spec copy in api/README.md.
func TestTestedVersionMatchesSpec(t *testing.T) {
	readme, err := os.ReadFile("../../api/README.md")
	if err != nil {
		t.Fatal(err)
	}
	if want := "| Tag | `v" + TestedVersion + "` |"; !strings.Contains(string(readme), want) {
		t.Errorf("api/README.md has no line %q: update TestedVersion when the spec moves", want)
	}
}

func TestClient_validationErrorKeepsMessages(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Validation failed.","errors":{"name":["The name must be at least 3 characters."],"foo":["This field is not allowed."]}}`))
	}, "")
	_, err := c.CreateProject(t.Context(), CreateProjectRequest{Name: "x"})
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error %v is not *APIError", err)
	}
	if apiErr.StatusCode != http.StatusUnprocessableEntity || IsNotFound(err) {
		t.Errorf("status = %d, want 422", apiErr.StatusCode)
	}
	want := "POST /projects: HTTP 422: Validation failed.\n" +
		"  foo: This field is not allowed.\n" +
		"  name: The name must be at least 3 characters."
	if err.Error() != want {
		t.Errorf("error =\n%s\nwant\n%s", err.Error(), want)
	}
}

func TestClient_validationErrorWithStringField(t *testing.T) {
	// Some Coolify checks answer {"errors": {"field": "message"}} instead of a list.
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Validation failed.","errors":{"dockerfile":"The dockerfile should be base64 encoded."}}`))
	}, "")
	_, err := c.CreateProject(t.Context(), CreateProjectRequest{Name: "demo"})
	want := "POST /projects: HTTP 422: Validation failed.\n  dockerfile: The dockerfile should be base64 encoded."
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestClient_nonJSONError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>Bad Gateway</html>"))
	}, "")
	err := c.DeleteProject(t.Context(), "x")
	if want := "DELETE /projects/x: HTTP 502: <html>Bad Gateway</html>"; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestNew_validation(t *testing.T) {
	for _, endpoint := range []string{
		"", "coolify.example.com", "ftp://coolify.example.com", "https://",
		"https://coolify.example.com", "https://coolify.example.com/api", "https://coolify.example.com/api/v1?x=1",
	} {
		if _, err := New(Config{Endpoint: endpoint, Token: "t"}); err == nil {
			t.Errorf("New(endpoint %q) succeeded, want error", endpoint)
		}
	}
	for _, endpoint := range []string{"https://coolify.example.com/api/v1", "http://10.0.0.5:8000/api/v1/", "https://example.com/coolify/api/v1"} {
		if _, err := New(Config{Endpoint: endpoint, Token: "t"}); err != nil {
			t.Errorf("New(endpoint %q) = %v, want no error", endpoint, err)
		}
	}
	if _, err := New(Config{Endpoint: "https://coolify.example.com/api/v1"}); err == nil {
		t.Error("New without token succeeded, want error")
	}
}

// TestClient_noRedirects: a redirect is an error. Following it would turn the DELETE into a
// GET of the login page that answers 200.
func TestClient_noRedirects(t *testing.T) {
	var deletes int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deletes++
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}, "")
	err := c.DeleteProject(t.Context(), "x")
	if err == nil || !strings.Contains(err.Error(), `HTTP 302 redirect to "/login"`) {
		t.Errorf("error = %v, want the redirect", err)
	}
	if deletes != 1 {
		t.Errorf("DELETE sent %d times, want 1", deletes)
	}
}

// TestClient_retriesTooManyRequests: a 429 with a short or zero Retry-After is sent again with
// the same body after the backoff; a long one is returned at once.
func TestClient_retriesTooManyRequests(t *testing.T) {
	retryBackoff = 10 * time.Millisecond
	t.Cleanup(func() { retryBackoff = time.Second })
	var bodies []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if len(bodies) < 3 {
			// Coolify sends 0 at the end of the rate limit window.
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"uuid":"abc"}`))
	}, "")
	start := time.Now()
	uuid, err := c.CreateProject(t.Context(), CreateProjectRequest{Name: "retry"})
	if waited := time.Since(start); waited < 30*time.Millisecond {
		t.Errorf("retried after %v, want at least the backoff of 10ms + 20ms", waited)
	}
	if err != nil || uuid != "abc" {
		t.Fatalf("CreateProject = %q, %v; want abc", uuid, err)
	}
	if len(bodies) != 3 || bodies[0] != bodies[2] || !strings.Contains(bodies[2], `"name":"retry"`) {
		t.Errorf("requests = %q, want 3 with the same body", bodies)
	}

	var calls int
	c = newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "300")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"Too many failed API requests. Retry after 300 seconds."}`))
	}, "")
	_, err = c.GetProject(t.Context(), "x")
	if err == nil || !strings.Contains(err.Error(), "HTTP 429: Too many failed API requests.") || calls != 1 {
		t.Errorf("error = %v after %d calls, want the 429 after 1 call", err, calls)
	}
}

// TestRequestsMatchSpec makes sure every request type only has fields that the
// operation's request body in api/openapi.json declares. Coolify answers 422
// "This field is not allowed." for any other field.
func TestRequestsMatchSpec(t *testing.T) {
	for _, c := range []struct {
		opID string
		req  any
	}{
		{"create-project", CreateProjectRequest{}},
		{"update-project-by-uuid", UpdateProjectRequest{}},
		{"create-private-key", CreatePrivateKeyRequest{}},
		{"update-private-key", UpdatePrivateKeyRequest{}},
		{"create-environment", CreateEnvironmentRequest{}},
		{"update-environment", UpdateEnvironmentRequest{}},
		{"create-server", CreateServerRequest{}},
		{"update-server-by-uuid", UpdateServerRequest{}},
		{"create-server-destination", CreateDestinationRequest{}},
		{"update-destination-by-uuid", UpdateDestinationRequest{}},
		{"create-dockerimage-application", CreateDockerImageApplicationRequest{}},
		{"create-public-application", CreatePublicApplicationRequest{}},
		{"update-application-by-uuid", UpdateApplicationRequest{}},
		{"update-database-by-uuid", UpdateDatabaseRequest{}},
		{"move-database-by-uuid", MoveRequest{}},
		{"move-service-by-uuid", MoveRequest{}},
		{"create-service", CreateServiceRequest{}},
		{"create-env-by-application-uuid", ApplicationEnvRequest{}},
		{"update-env-by-application-uuid", ApplicationEnvRequest{}},
		{"create-env-by-database-uuid", EnvRequest{}},
		{"update-env-by-database-uuid", EnvRequest{}},
		{"create-env-by-service-uuid", EnvRequest{}},
		{"update-env-by-service-uuid", EnvRequest{}},
		{"create-team-shared-env", EnvRequest{}},
		{"update-team-shared-env", EnvRequest{}},
		{"create-project-shared-env", EnvRequest{}},
		{"update-project-shared-env", EnvRequest{}},
		{"create-environment-shared-env", EnvRequest{}},
		{"update-environment-shared-env", EnvRequest{}},
		{"create-server-shared-env", EnvRequest{}},
		{"update-server-shared-env", EnvRequest{}},
		{"update-service-by-uuid", UpdateServiceRequest{}},
		{"create-dockerfile-application", CreateDockerfileApplicationRequest{}},
		{"create-private-deploy-key-application", CreateDeployKeyApplicationRequest{}},
		{"create-private-github-app-application", CreateGithubAppApplicationRequest{}},
		{"move-application-by-uuid", MoveApplicationRequest{}},
		{"create-private-gitea-app-application", CreateGiteaAppApplicationRequest{}},
		{"create-tag", TagRequest{}},
		{"update-tag-by-uuid", TagRequest{}},
		{"create-tag-by-application-uuid", AddTagsRequest{}},
		{"create-tag-by-database-uuid", AddTagsRequest{}},
		{"create-tag-by-service-uuid", AddTagsRequest{}},
		{"create-scheduled-task-by-application-uuid", ScheduledTaskRequest{}},
		{"update-scheduled-task-by-application-uuid", ScheduledTaskRequest{}},
		{"create-scheduled-task-by-service-uuid", ScheduledTaskRequest{}},
		{"update-scheduled-task-by-service-uuid", ScheduledTaskRequest{}},
		{"create-s3-storage", CreateS3StorageRequest{}},
		{"update-s3-storage-by-uuid", UpdateS3StorageRequest{}},
		{"create-github-app", CreateGithubAppRequest{}},
		{"updateGithubApp", UpdateGithubAppRequest{}},
		{"create-gitlab-app", CreateGitlabAppRequest{}},
		{"updateGitlabApp", UpdateGitlabAppRequest{}},
		{"create-storage-by-application-uuid", CreateStorageRequest{}},
		{"create-storage-by-database-uuid", CreateStorageRequest{}},
		{"create-storage-by-service-uuid", CreateServiceStorageRequest{}},
		{"update-storage-by-application-uuid", UpdateStorageRequest{}},
		{"update-storage-by-database-uuid", UpdateStorageRequest{}},
		{"update-storage-by-service-uuid", UpdateStorageRequest{}},
		{"set-application-storage-backup-schedule", StorageBackupRequest{}},
		{"set-database-storage-backup-schedule", StorageBackupRequest{}},
		{"set-service-storage-backup-schedule", StorageBackupRequest{}},
		{"create-cloud-token", CreateCloudTokenRequest{}},
		{"update-cloud-token-by-uuid", UpdateCloudTokenRequest{}},
		{"create-cloud-init-script", CreateCloudInitScriptRequest{}},
		{"update-cloud-init-script-by-uuid", UpdateCloudInitScriptRequest{}},
		{"create-database-backup", DatabaseBackupRequest{}},
		{"update-database-backup", DatabaseBackupRequest{}},
		{"create-secret-manager-integration-token", CreateIntegrationTokenRequest{}},
		{"update-integration-token-by-uuid", UpdateIntegrationTokenRequest{}},
		{"create-application-dns-record", DNSRecordRequest{}},
		{"create-service-dns-record", DNSRecordRequest{}},
		{"replace-application-dns-record", ReplaceDNSRecordRequest{}},
		{"replace-service-dns-record", ReplaceDNSRecordRequest{}},
		{"login-server-registry", LoginServerRegistryRequest{}},
		{"add-application-destination", AddApplicationDestinationRequest{}},
		{"patch-service-application-by-service-and-app-uuid", UpdateServiceApplicationRequest{}},
		{"patch-service-database-by-service-and-database-uuid", UpdateServiceDatabaseRequest{}},
		{"set-secret-manager-source", SetSecretManagerSourceRequest{}},
		{"create-hetzner-server", CreateHetznerServerRequest{}},
		{"create-digitalocean-server", CreateDigitalOceanServerRequest{}},
		{"create-vultr-server", CreateVultrServerRequest{}},
		{"create-hostinger-server", CreateHostingerServerRequest{}},
		{"update-server-by-uuid", UpdateCloudServerRequest{}},
		{"validate-server-by-uuid", ValidateServerRequest{}},
		{"update-database-backup", RunDatabaseBackupRequest{}},
		{"run-server-docker-cleanup", RunDockerCleanupRequest{}},
	} {
		allowed := specRequestFields(t, c.opID)
		for _, field := range jsonFields(reflect.TypeOf(c.req)) {
			if !allowed[field] {
				t.Errorf("%T sends %q, which %s does not accept (spec fields: %v)", c.req, field, c.opID, allowed)
			}
		}
	}
}

// specMissingFields are fields that the controller accepts but the spec does not list (the spec
// is not exact, AGENTS.md quirk 12). Each entry names the controller line that allows it.
var specMissingFields = map[string][]string{
	// $allowedFields of the MongoDB branch of create_database():
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2698
	"create-database-mongodb": {"mongo_initdb_root_password", "mongo_initdb_database"},
	// $allowedFields of create_env and update_env_by_uuid of ApplicationsController:
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4661
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4311
	"create-env-by-application-uuid": {"is_runtime", "is_buildtime", "comment"},
	"update-env-by-application-uuid": {"is_runtime", "is_buildtime", "comment"},
	// The validators of create_env and update_env_by_uuid (no allowed-fields check there):
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L4286
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L4004
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1866
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1584
	"create-env-by-database-uuid": {"comment"},
	"update-env-by-database-uuid": {"comment"},
	"create-env-by-service-uuid":  {"comment"},
	"update-env-by-service-uuid":  {"comment"},
	// $allAllowedFields and the validator of create_storage (host file mounts):
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5917
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L4569
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L2588
	"create-storage-by-application-uuid": {"is_host_file"},
	"create-storage-by-database-uuid":    {"is_host_file"},
	"create-storage-by-service-uuid":     {"is_host_file"},
	// The spec has no request body for the notification channels: the allowed fields are the
	// model's $fillable without team_id (allowedFields), checked with the rules of channelConfig:
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/NotificationsController.php#L27-L219
	"update-current-team-email-notifications":    NotificationFields["email"],
	"update-current-team-discord-notifications":  NotificationFields["discord"],
	"update-current-team-slack-notifications":    NotificationFields["slack"],
	"update-current-team-telegram-notifications": NotificationFields["telegram"],
	"update-current-team-pushover-notifications": NotificationFields["pushover"],
	"update-current-team-webhook-notifications":  NotificationFields["webhook"],
	// The spec has no request body for the instance email settings: FIELDS and the validator of update():
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/InstanceEmailSettingsController.php#L15-L21
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/InstanceEmailSettingsController.php#L59-L76
	"update-instance-email-settings": InstanceEmailFields,
	// The spec has no request body for the DigitalOcean, Vultr and Hostinger creates: $allowedFields
	// (without the deprecated cloud_provider_token_id):
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DigitalOceanController.php#L219-L232
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/VultrController.php#L202-L215
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/HostingerController.php#L135-L147
	"create-digitalocean-server": {"cloud_provider_token_uuid", "region", "size", "image", "name", "private_key_uuid",
		"enable_ipv6", "monitoring", "digitalocean_ssh_key_ids", "cloud_init_script", "instant_validate"},
	"create-vultr-server": {"cloud_provider_token_uuid", "region", "plan", "os_id", "name", "private_key_uuid",
		"enable_ipv6", "disable_public_ipv4", "vultr_ssh_key_ids", "cloud_init_script", "instant_validate"},
	"create-hostinger-server": {"cloud_provider_token_uuid", "item_id", "data_center_id", "template_id", "name",
		"private_key_uuid", "enable_backups", "public_key_ids", "post_install_script_id", "instant_validate"},
	// One $allowedFields serves every create variant, and the update has its own; the spec lists
	// fewer fields per variant:
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1617
	// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L3668
	"create-dockerfile-application": {"publish_directory", "install_command", "build_command", "start_command", "is_static", "is_spa",
		"static_image", "custom_network_aliases", "custom_nginx_configuration", "git_commit_sha", "watch_paths", "is_auto_deploy_enabled",
		"is_preserve_repository_enabled", "health_check_type", "health_check_command", "dockerfile_location", "dockerfile_target_build",
		"docker_compose_location", "docker_compose_custom_start_command", "docker_compose_custom_build_command", "docker_compose_domains"},
	"create-dockerimage-application": {"base_directory", "publish_directory", "install_command", "build_command", "start_command", "is_static",
		"is_spa", "static_image", "custom_network_aliases", "custom_nginx_configuration", "git_commit_sha", "watch_paths",
		"is_auto_deploy_enabled", "is_preserve_repository_enabled", "health_check_type", "health_check_command", "dockerfile_location",
		"dockerfile_target_build", "docker_compose_location", "docker_compose_custom_start_command", "docker_compose_custom_build_command",
		"docker_compose_domains"},
	"create-private-deploy-key-application": {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"create-private-gitea-app-application":  {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"create-private-github-app-application": {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"create-public-application":             {"custom_network_aliases", "custom_nginx_configuration", "health_check_type", "health_check_command"},
	"update-application-by-uuid": {"static_image", "custom_network_aliases", "custom_nginx_configuration", "is_http_basic_auth_enabled",
		"http_basic_auth_username", "http_basic_auth_password", "health_check_type", "health_check_command"},
}

// TestSettingsFieldsMatchSpec: the fields that the settings updates may send are accepted by the
// operation (the requests are maps, so TestRequestsMatchSpec cannot read their fields).
func TestSettingsFieldsMatchSpec(t *testing.T) {
	ops := map[string][]string{"update-token-team": TeamFields, "update-instance-email-settings": InstanceEmailFields}
	for _, channel := range NotificationChannels {
		ops["update-current-team-"+channel+"-notifications"] = NotificationFields[channel]
	}
	for op, fields := range ops {
		allowed := specRequestFields(t, op)
		for _, field := range fields {
			if !allowed[field] {
				t.Errorf("%s does not accept %q", op, field)
			}
		}
	}
}

// TestUpdateSettings_refusesOtherFields: a field that the endpoint does not accept is never sent.
func TestUpdateSettings_refusesOtherFields(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	}, "")
	if _, err := c.UpdateTeam(t.Context(), map[string]any{"name": "x"}); err == nil || !strings.Contains(err.Error(), `field "name" is not accepted`) {
		t.Errorf("error = %v, want the field error", err)
	}
}

func TestSettings_values(t *testing.T) {
	s := Settings{}
	if err := json.Unmarshal([]byte(`{"on":true,"off":0,"one":1,"null":null,"port":587,"text":"x","port_text":"25","bad":[1]}`), &s); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]*bool{"on": new(true), "off": new(false), "one": new(true), "null": nil} {
		got, present, err := s.Bool(name)
		if err != nil || !present || !reflect.DeepEqual(got, want) {
			t.Errorf("Bool(%s) = %v, %t, %v; want %v", name, got, present, err, want)
		}
	}
	if got, present, err := s.Int64("port"); err != nil || !present || *got != 587 {
		t.Errorf("Int64(port) = %v, %t, %v", got, present, err)
	}
	if got, _, err := s.Int64("port_text"); err != nil || *got != 25 {
		t.Errorf("Int64(port_text) = %v, %v", got, err)
	}
	if got, _, err := s.String("text"); err != nil || *got != "x" {
		t.Errorf("String(text) = %v, %v", got, err)
	}
	if _, present, err := s.String("hidden"); present || err != nil {
		t.Errorf("String(hidden) present = %t, %v; want missing", present, err)
	}
	for _, check := range []func(string) error{
		func(n string) error { _, _, err := s.Bool(n); return err },
		func(n string) error { _, _, err := s.Int64(n); return err },
		func(n string) error { _, _, err := s.String(n); return err },
	} {
		if check("bad") == nil {
			t.Error("a list was accepted as a value")
		}
	}
}

func specRequestFields(t *testing.T, operationID string) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	// resolve follows a {"$ref": "#/components/..."} to its target.
	resolve := func(v any) map[string]any {
		m, _ := v.(map[string]any)
		for ref, ok := m["$ref"].(string); ok; ref, ok = m["$ref"].(string) {
			var target any = spec
			for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
				parent, _ := target.(map[string]any)
				target = parent[part]
			}
			m, _ = target.(map[string]any)
		}
		return m
	}
	paths, _ := spec["paths"].(map[string]any)
	for _, ops := range paths {
		methods, _ := ops.(map[string]any)
		for _, op := range methods {
			o, ok := op.(map[string]any)
			if !ok || o["operationId"] != operationID {
				continue
			}
			fields := map[string]bool{}
			content, _ := resolve(o["requestBody"])["content"].(map[string]any)
			schema := resolve(resolve(content["application/json"])["schema"])
			props, _ := schema["properties"].(map[string]any)
			for name := range props {
				fields[name] = true
			}
			for _, name := range specMissingFields[operationID] {
				fields[name] = true
			}
			return fields
		}
	}
	t.Fatalf("operation %s not in api/openapi.json", operationID)
	return nil
}

func jsonFields(typ reflect.Type) []string {
	var fields []string
	for i := range typ.NumField() {
		field := typ.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch {
		case field.Anonymous && name == "":
			fields = append(fields, jsonFields(field.Type)...) // encoding/json promotes these fields
		case name != "" && name != "-":
			fields = append(fields, name)
		}
	}
	return fields
}

// TestDatabaseTypeFieldsMatchSpec: every type field and the shared fields are accepted by the
// create operation of the type and by the update.
func TestDatabaseTypeFieldsMatchSpec(t *testing.T) {
	update := specRequestFields(t, "update-database-by-uuid")
	for dbType, fields := range DatabaseTypeFields {
		create := specRequestFields(t, "create-database-"+dbType)
		shared := jsonFields(reflect.TypeOf(CreateDatabaseRequest{}))
		if dbType == "sqlite" {
			shared = slices.DeleteFunc(shared, func(f string) bool { return f == "is_public" || f == "public_port" || f == "public_port_timeout" })
		}
		for _, field := range append(shared, fields...) {
			if !create[field] {
				t.Errorf("create-database-%s does not accept %q", dbType, field)
			}
		}
		for _, field := range fields {
			if !update[field] {
				t.Errorf("update-database-by-uuid does not accept %q", field)
			}
		}
	}
}

// TestApplicationExtraFieldsMatchSpec: every create variant and the update accept the extra
// fields; the HTTPS credentials only the public variant and the update.
func TestApplicationExtraFieldsMatchSpec(t *testing.T) {
	ops := map[string][]string{"update-application-by-uuid": append(slices.Clone(ApplicationExtraFields), ApplicationGitHTTPSFields...),
		"create-public-application": append(append(slices.Clone(ApplicationExtraFields), ApplicationGitHTTPSFields...), ApplicationCreateOnlyFields...)}
	for _, op := range []string{"dockerimage", "dockerfile", "private-deploy-key", "private-github-app", "private-gitea-app"} {
		ops["create-"+op+"-application"] = append(slices.Clone(ApplicationExtraFields), ApplicationCreateOnlyFields...)
	}
	for op, fields := range ops {
		allowed := specRequestFields(t, op)
		for _, field := range fields {
			if !allowed[field] {
				t.Errorf("%s does not accept %q", op, field)
			}
		}
	}
}

// TestServerSettingFieldsMatchSpec: the PATCH of every server setting accepts each field.
func TestServerSettingFieldsMatchSpec(t *testing.T) {
	for setting, fields := range ServerSettingFields {
		update := specRequestFields(t, "update-server-"+setting)
		for _, field := range fields {
			if !update[field] {
				t.Errorf("update-server-%s does not accept %q", setting, field)
			}
		}
	}
}

func TestDatabaseRequestJSON(t *testing.T) {
	name := "db"
	b, err := json.Marshal(CreateDatabaseRequest{
		Placement:      Placement{ProjectUUID: "p", EnvironmentUUID: "e", ServerUUID: "s"},
		DatabaseFields: DatabaseFields{Name: &name},
		TypeFields:     map[string]any{"postgres_user": "app"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"environment_uuid":"e","name":"db","postgres_user":"app","project_uuid":"p","server_uuid":"s"}`; string(b) != want {
		t.Errorf("body = %s, want %s", b, want)
	}
}

// TestDeleteOptionsQuery: every delete option is sent, also the false ones, so Coolify's defaults
// (which delete the volumes) never apply.
func TestDeleteOptionsQuery(t *testing.T) {
	var got string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.Path + "?" + r.URL.RawQuery
		_, _ = w.Write([]byte(`{"message":"Database deletion request queued."}`))
	}, "")
	if err := c.DeleteDatabase(t.Context(), "db", DeleteOptions{DeleteConfigurations: true, DockerCleanup: true}); err != nil {
		t.Fatal(err)
	}
	want := "DELETE /api/v1/databases/db?delete_backups=false&delete_configurations=true&delete_connected_networks=false&delete_volumes=false&docker_cleanup=true"
	if got != want {
		t.Errorf("request = %s, want %s", got, want)
	}
}

func TestVersionOlder(t *testing.T) {
	for _, c := range []struct {
		v     string
		older bool
	}{
		{"4.7.9", true}, {"4.6.12", true}, {"3.12.36", true}, {"4.0.0-beta.420", true}, {"4.7.10-beta.1", true},
		{"4.7.10", false}, {"v4.7.10", false}, {"4.7.11", false}, {"4.8.0-beta.1", false}, {"5.0.0", false},
		{"", false}, {"unknown", false}, {"4.7", false},
	} {
		if got := VersionOlder(c.v, "4.7.10"); got != c.older {
			t.Errorf("VersionOlder(%q, 4.7.10) = %v, want %v", c.v, got, c.older)
		}
	}
}

// TestNeedsVersion: the message names the item, the version it needs and the instance version;
// the version is read once.
func TestNeedsVersion(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		_, _ = w.Write([]byte("4.5.3\n"))
	}))
	t.Cleanup(srv.Close)
	c, err := New(Config{Endpoint: srv.URL + "/api/v1", Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.NeedsVersion(t.Context(), "coolify_tag", "4.5.0"); got != "" {
		t.Errorf("NeedsVersion(4.5.0) = %q, want none", got)
	}
	want := "coolify_tag needs Coolify v4.7.0 or newer; the instance runs v4.5.3. Update Coolify, or remove coolify_tag from the configuration."
	if got := c.NeedsVersion(t.Context(), "coolify_tag", "4.7.0"); got != want {
		t.Errorf("NeedsVersion(4.7.0) = %q, want %q", got, want)
	}
	if requests != 1 {
		t.Errorf("GET /version sent %d times, want 1", requests)
	}
}
