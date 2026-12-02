package client

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"testing"
)

// TestActionRequests: the operations send the method, path and query that Coolify routes.
func TestActionRequests(t *testing.T) {
	var got []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body := ""
		if r.ContentLength > 0 {
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			raw, _ := json.Marshal(b)
			body = " " + string(raw)
		}
		got = append(got, r.Method+" "+r.URL.RequestURI()+body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}, "")
	ctx := t.Context()
	calls := []func() error{
		func() error { _, err := c.DeployByUUIDs(ctx, []string{"a", "b"}, true, ""); return err },
		func() error { _, err := c.DeployByTags(ctx, []string{"web"}, false, ""); return err },
		func() error { _, err := c.DeployByTags(ctx, []string{"web"}, false, "building"); return err },
		func() error { _, err := c.GetDeployment(ctx, "d"); return err },
		func() error {
			_, err := c.RunResourceOperation(ctx, "services", "s", "stop", url.Values{"docker_cleanup": {"false"}})
			return err
		},
		func() error { _, err := c.RunResourceOperation(ctx, "databases", "db", "start", nil); return err },
		func() error {
			_, err := c.RunServiceContainerOperation(ctx, "s", "applications", "a", "start", url.Values{"force": {"true"}, "latest": {"true"}})
			return err
		},
		func() error {
			_, err := c.RunServiceContainerOperation(ctx, "s", "databases", "d", "stop", nil)
			return err
		},
		func() error { _, err := c.ValidateServer(ctx, "srv", false); return err },
		func() error { _, err := c.ValidateServer(ctx, "srv", true); return err },
		func() error { _, err := c.ValidateS3Storage(ctx, "s3"); return err },
		func() error { _, err := c.ValidateCloudToken(ctx, "ct"); return err },
		func() error { _, err := c.RunDatabaseBackup(ctx, "db", "b"); return err },
		func() error { _, err := c.ExecuteScheduledTask(ctx, "services", "s", "t"); return err },
		func() error { _, err := c.RunDockerCleanup(ctx, "srv", RunDockerCleanupRequest{}); return err },
		func() error {
			no := false
			_, err := c.RunDockerCleanup(ctx, "srv", RunDockerCleanupRequest{DeleteUnusedVolumes: &no})
			return err
		},
		func() error { _, err := c.RunStorageBackup(ctx, "databases", "db", "st"); return err },
		func() error { _, err := c.RestartProxy(ctx, "srv"); return err },
		func() error { _, err := c.SyncDNSZones(ctx, "it"); return err },
		func() error { _, err := c.ImportSecretManagerKeys(ctx, "applications", "a"); return err },
	}
	for _, call := range calls {
		if err := call(); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"POST /api/v1/deploy?force=true&uuid=a%2Cb",
		"POST /api/v1/deploy?tag=web",
		"POST /api/v1/deploy?cancel_previous=building&tag=web",
		"GET /api/v1/deployments/d",
		"POST /api/v1/services/s/stop?docker_cleanup=false",
		"POST /api/v1/databases/db/start",
		"POST /api/v1/services/s/applications/a/start?force=true&latest=true",
		"POST /api/v1/services/s/databases/d/stop",
		"POST /api/v1/servers/srv/validate",
		`POST /api/v1/servers/srv/validate {"install":true}`,
		"POST /api/v1/s3-storages/s3/validate",
		"POST /api/v1/cloud-tokens/ct/validate",
		`PATCH /api/v1/databases/db/backups/b {"backup_now":true}`,
		"POST /api/v1/services/s/scheduled-tasks/t/execute",
		"POST /api/v1/servers/srv/docker-cleanup/run",
		`POST /api/v1/servers/srv/docker-cleanup/run {"delete_unused_volumes":false}`,
		"POST /api/v1/databases/db/storages/st/backups/run",
		"POST /api/v1/servers/srv/proxy/restart",
		"POST /api/v1/security/integration-tokens/it/sync-zones",
		"POST /api/v1/applications/a/secret-manager/import",
	}
	if !slices.Equal(got, want) {
		t.Errorf("requests:\n%q\nwant:\n%q", got, want)
	}
}

// TestActionQueryParamsMatchSpec: the operations exist in the spec and take the query parameters
// that the provider sends.
func TestActionQueryParamsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Parameters  []struct {
				Name string `json:"name"`
				In   string `json:"in"`
			} `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	params := map[string][]string{}
	for _, methods := range spec.Paths {
		for _, op := range methods {
			params[op.OperationID] = []string{}
			for _, p := range op.Parameters {
				if p.In == "query" {
					params[op.OperationID] = append(params[op.OperationID], p.Name)
				}
			}
		}
	}
	for opID, sent := range map[string][]string{
		"deploy-by-tag-or-uuid":                                    {"uuid", "tag", "force", "cancel_previous"},
		"get-deployment-by-uuid":                                   nil,
		"start-application-by-uuid":                                {"force"},
		"stop-application-by-uuid":                                 {"docker_cleanup"},
		"restart-application-by-uuid":                              nil,
		"start-service-by-uuid":                                    nil,
		"stop-service-by-uuid":                                     {"docker_cleanup"},
		"restart-service-by-uuid":                                  {"latest"},
		"start-database-by-uuid":                                   nil,
		"stop-database-by-uuid":                                    {"docker_cleanup"},
		"restart-database-by-uuid":                                 nil,
		"post-start-service-application-by-service-and-app-uuid":   {"force", "latest"},
		"post-stop-service-application-by-service-and-app-uuid":    nil,
		"post-restart-service-application-by-service-and-app-uuid": nil,
		"start-service-database-by-service-and-database-uuid":      {"force", "latest"},
		"stop-service-database-by-service-and-database-uuid":       nil,
		"restart-service-database-by-service-and-database-uuid":    nil,
		"validate-s3-storage-by-uuid":                              nil,
		"validate-cloud-token-by-uuid":                             nil,
	} {
		accepted, ok := params[opID]
		if !ok {
			t.Errorf("operation %s not in api/openapi.json", opID)
			continue
		}
		for _, name := range sent {
			if !slices.Contains(accepted, name) {
				t.Errorf("%s: the provider sends the query parameter %q, the spec has %v", opID, name, accepted)
			}
		}
	}
}
