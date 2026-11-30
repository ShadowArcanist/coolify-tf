package client

import (
	"context"
	"net/http"
	"net/url"
)

// Environment is the answer of GET /projects/{uuid}/{environment_name_or_uuid}. Coolify also
// returns every application, database and service of the environment; only what the provider
// uses is decoded.
type Environment struct {
	UUID        string  `json:"uuid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// CreateEnvironmentRequest is the body of POST /projects/{uuid}/environments (operationId
// create-environment). The endpoint accepts only the name.
type CreateEnvironmentRequest struct {
	Name string `json:"name"`
}

// UpdateEnvironmentRequest is the body of PATCH /projects/{uuid}/environments/{environment}
// (operationId update-environment). Description is always sent: null clears it.
type UpdateEnvironmentRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// The environment routes take a name or a uuid and look for the name first, so the provider
// always calls them with the uuid.
func environmentPath(projectUUID, environmentUUID string) string {
	return "/projects/" + url.PathEscape(projectUUID) + "/environments/" + url.PathEscape(environmentUUID)
}

// CreateEnvironment creates an environment in the project and returns its uuid.
func (c *Client) CreateEnvironment(ctx context.Context, projectUUID string, req CreateEnvironmentRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/projects/"+url.PathEscape(projectUUID)+"/environments", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// GetEnvironment returns the environment. A missing project or environment is an *APIError
// with status 404. The route is /projects/{uuid}/{environment}, without "/environments".
func (c *Client) GetEnvironment(ctx context.Context, projectUUID, environmentUUID string) (*Environment, error) {
	var out Environment
	if err := c.do(ctx, http.MethodGet, "/projects/"+url.PathEscape(projectUUID)+"/"+url.PathEscape(environmentUUID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateEnvironment changes the name and the description of the environment.
func (c *Client) UpdateEnvironment(ctx context.Context, projectUUID, environmentUUID string, req UpdateEnvironmentRequest) error {
	return c.do(ctx, http.MethodPatch, environmentPath(projectUUID, environmentUUID), req, nil)
}

// DeleteEnvironment deletes the environment. Coolify refuses (400) while it has resources.
func (c *Client) DeleteEnvironment(ctx context.Context, projectUUID, environmentUUID string) error {
	return c.do(ctx, http.MethodDelete, environmentPath(projectUUID, environmentUUID), nil, nil)
}
