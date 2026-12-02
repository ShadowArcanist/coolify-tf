package client

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// Operations that do something once (deploy, start, validate, run now): the provider's Terraform
// actions use them. Most take their options as query parameters, as the spec documents them.

// DeployResult is one entry of the answer of POST /deploy (operationId deploy-by-tag-or-uuid).
// Only applications get a deployment uuid; services and databases start without a deployment.
type DeployResult struct {
	Message        string `json:"message"`
	ResourceUUID   string `json:"resource_uuid"`
	DeploymentUUID string `json:"deployment_uuid"`
}

// DeployByTagsResult is the answer of POST /deploy?tag=...: a message per resource and the
// deployments of the applications.
type DeployByTagsResult struct {
	Messages []string       `json:"message"`
	Details  []DeployResult `json:"details"`
}

// deployQuery is the query of POST /deploy. key is uuid or tag. cancelPrevious ("" for none sent)
// is none, queued or building (Coolify v4.7 and newer).
func deployQuery(key string, values []string, force bool, cancelPrevious string) url.Values {
	q := url.Values{key: {strings.Join(values, ",")}}
	if force {
		q.Set("force", "true")
	}
	if cancelPrevious != "" {
		q.Set("cancel_previous", cancelPrevious)
	}
	return q
}

// DeployByUUIDs deploys applications, services and databases. Coolify leaves out uuids it does not
// find (404 "No resources found." only when it finds none).
func (c *Client) DeployByUUIDs(ctx context.Context, uuids []string, force bool, cancelPrevious string) ([]DeployResult, error) {
	q := deployQuery("uuid", uuids, force, cancelPrevious)
	var out struct {
		Deployments []DeployResult `json:"deployments"`
	}
	if err := c.do(ctx, http.MethodPost, "/deploy?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return out.Deployments, nil
}

// DeployByTags deploys the applications and services with one of the tags (not databases).
// Coolify leaves out tags it does not find (404 "No resources found with this tag." when it finds
// none).
func (c *Client) DeployByTags(ctx context.Context, tags []string, force bool, cancelPrevious string) (*DeployByTagsResult, error) {
	q := deployQuery("tag", tags, force, cancelPrevious)
	var out DeployByTagsResult
	if err := c.do(ctx, http.MethodPost, "/deploy?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Deployment is the answer of GET /deployments/{uuid} (an application deployment). Status is
// queued, in_progress, finished, failed, cancelled-by-user or skipped.
type Deployment struct {
	DeploymentUUID  string `json:"deployment_uuid"`
	Status          string `json:"status"`
	ApplicationName string `json:"application_name"`
}

// GetDeployment returns the deployment. A missing deployment is an *APIError with status 404.
func (c *Client) GetDeployment(ctx context.Context, uuid string) (*Deployment, error) {
	var out Deployment
	if err := c.do(ctx, http.MethodGet, "/deployments/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// OperationResult is the answer of an operation: a message and, when the operation queued an
// application deployment, its uuid.
type OperationResult struct {
	Message        string `json:"message"`
	DeploymentUUID string `json:"deployment_uuid"`
}

// RunResourceOperation sends POST /<kind>/{uuid}/<operation>?<query>: kind is applications,
// services or databases, operation is start, stop or restart.
func (c *Client) RunResourceOperation(ctx context.Context, kind, uuid, operation string, query url.Values) (*OperationResult, error) {
	path := "/" + kind + "/" + url.PathEscape(uuid) + "/" + operation
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var out OperationResult
	if err := c.do(ctx, http.MethodPost, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RunServiceContainerOperation sends POST /services/{uuid}/<kind>/{container_uuid}/<operation>?<query>
// for one container of a service: kind is applications or databases, operation is start, stop or
// restart. Coolify queues the job and answers only a message
// (ServiceApplicationsController::action_start|action_restart|action_stop,
// ServiceDatabasesController::start|restart|stop).
func (c *Client) RunServiceContainerOperation(ctx context.Context, serviceUUID, kind, uuid, operation string, query url.Values) (string, error) {
	path := "/services/" + url.PathEscape(serviceUUID) + "/" + kind + "/" + url.PathEscape(uuid) + "/" + operation
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return c.operation(ctx, http.MethodPost, path, nil)
}

// ValidateServerRequest is the body of POST /servers/{uuid}/validate (operationId
// validate-server-by-uuid). Install needs the deploy permission.
type ValidateServerRequest struct {
	Install bool `json:"install"`
}

// ValidateServer starts the validation of the server in the background (201 "Validation
// started."). With install, Coolify also installs Docker and starts the proxy.
func (c *Client) ValidateServer(ctx context.Context, uuid string, install bool) (string, error) {
	var in any // without install no body: Coolify does not need one
	if install {
		in = ValidateServerRequest{Install: true}
	}
	return c.operation(ctx, http.MethodPost, "/servers/"+url.PathEscape(uuid)+"/validate", in)
}

// ValidationResult is the answer of a validation that Coolify runs at once: whether the
// connection works and why not.
type ValidationResult struct {
	Valid   bool   `json:"valid"`
	Message string `json:"message"`
}

// ValidateS3Storage connects to the storage (POST /s3-storages/{uuid}/validate).
func (c *Client) ValidateS3Storage(ctx context.Context, uuid string) (*ValidationResult, error) {
	var out ValidationResult
	if err := c.do(ctx, http.MethodPost, "/s3-storages/"+url.PathEscape(uuid)+"/validate", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ValidateCloudToken checks the token with the cloud's API (POST /cloud-tokens/{uuid}/validate).
func (c *Client) ValidateCloudToken(ctx context.Context, uuid string) (*ValidationResult, error) {
	var out ValidationResult
	if err := c.do(ctx, http.MethodPost, "/cloud-tokens/"+url.PathEscape(uuid)+"/validate", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RunDatabaseBackupRequest is the body of PATCH /databases/{uuid}/backups/{scheduled_backup_uuid}
// (operationId update-database-backup) that only runs the backup now.
type RunDatabaseBackupRequest struct {
	BackupNow bool `json:"backup_now"`
}

// RunDatabaseBackup runs the scheduled backup now. Coolify has no route for that: an update with
// backup_now starts DatabaseBackupJob and changes nothing else.
func (c *Client) RunDatabaseBackup(ctx context.Context, databaseUUID, backupUUID string) (string, error) {
	return c.operation(ctx, http.MethodPatch, "/databases/"+url.PathEscape(databaseUUID)+"/backups/"+url.PathEscape(backupUUID),
		RunDatabaseBackupRequest{BackupNow: true})
}

// ExecuteScheduledTask runs the task of an application or service now (kind applications or
// services).
func (c *Client) ExecuteScheduledTask(ctx context.Context, kind, uuid, taskUUID string) (string, error) {
	return c.operation(ctx, http.MethodPost, "/"+kind+"/"+url.PathEscape(uuid)+"/scheduled-tasks/"+url.PathEscape(taskUUID)+"/execute", nil)
}

// RunDockerCleanupRequest is the body of POST /servers/{uuid}/docker-cleanup/run (operationId
// run-server-docker-cleanup). A missing field takes the server's Docker cleanup setting.
type RunDockerCleanupRequest struct {
	DeleteUnusedVolumes  *bool `json:"delete_unused_volumes,omitempty"`
	DeleteUnusedNetworks *bool `json:"delete_unused_networks,omitempty"`
}

// RunDockerCleanup starts the Docker cleanup of the server.
func (c *Client) RunDockerCleanup(ctx context.Context, serverUUID string, req RunDockerCleanupRequest) (string, error) {
	var in any // without options no body: Coolify takes the server's settings
	if req.DeleteUnusedVolumes != nil || req.DeleteUnusedNetworks != nil {
		in = req
	}
	return c.operation(ctx, http.MethodPost, "/servers/"+url.PathEscape(serverUUID)+"/docker-cleanup/run", in)
}

// RunStorageBackup runs the backup schedule of a storage now (kind applications, services or
// databases).
func (c *Client) RunStorageBackup(ctx context.Context, kind, uuid, storageUUID string) (string, error) {
	return c.operation(ctx, http.MethodPost, "/"+kind+"/"+url.PathEscape(uuid)+"/storages/"+url.PathEscape(storageUUID)+"/backups/run", nil)
}

// RestartProxy restarts the proxy of the server in the background.
func (c *Client) RestartProxy(ctx context.Context, serverUUID string) (string, error) {
	return c.operation(ctx, http.MethodPost, "/servers/"+url.PathEscape(serverUUID)+"/proxy/restart", nil)
}

// SyncDNSZones reads the zones of a Cloudflare integration token again and returns how many
// there are.
func (c *Client) SyncDNSZones(ctx context.Context, tokenUUID string) (int, error) {
	var out struct {
		ZonesCount int `json:"zones_count"`
	}
	if err := c.do(ctx, http.MethodPost, "/security/integration-tokens/"+url.PathEscape(tokenUUID)+"/sync-zones", nil, &out); err != nil {
		return 0, err
	}
	return out.ZonesCount, nil
}

// SecretManagerImport is the answer of POST /{resource_type}/{uuid}/secret-manager/import: the
// keys that got an environment variable and the keys that are no valid variable names.
type SecretManagerImport struct {
	Imported []string `json:"imported"`
	Skipped  []string `json:"skipped"`
}

// ImportSecretManagerKeys creates an environment variable KEY={{vault.KEY}} for every key of the
// resource's secret manager that has none (kind applications, services or databases).
func (c *Client) ImportSecretManagerKeys(ctx context.Context, kind, uuid string) (*SecretManagerImport, error) {
	var out SecretManagerImport
	if err := c.do(ctx, http.MethodPost, "/"+kind+"/"+url.PathEscape(uuid)+"/secret-manager/import", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// operation sends a request whose answer is {"message": ...} and returns the message.
func (c *Client) operation(ctx context.Context, method, path string, in any) (string, error) {
	var out OperationResult
	if err := c.do(ctx, method, path, in, &out); err != nil {
		return "", err
	}
	return out.Message, nil
}
