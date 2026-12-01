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

// DeployByUUIDs deploys applications, services and databases. Coolify leaves out uuids it does not
// find (404 "No resources found." only when it finds none).
func (c *Client) DeployByUUIDs(ctx context.Context, uuids []string, force bool) ([]DeployResult, error) {
	q := url.Values{"uuid": {strings.Join(uuids, ",")}}
	if force {
		q.Set("force", "true")
	}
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
func (c *Client) DeployByTags(ctx context.Context, tags []string, force bool) (*DeployByTagsResult, error) {
	q := url.Values{"tag": {strings.Join(tags, ",")}}
	if force {
		q.Set("force", "true")
	}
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
	var out OperationResult
	if err := c.do(ctx, http.MethodPost, "/servers/"+url.PathEscape(uuid)+"/validate", in, &out); err != nil {
		return "", err
	}
	return out.Message, nil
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
