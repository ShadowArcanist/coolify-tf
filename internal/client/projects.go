package client

import (
	"context"
	"net/http"
	"net/url"
)

// Project is the answer of GET /projects/{uuid}.
// Coolify also returns id, team_id, timestamps and environments; only what
// the provider uses is decoded.
type Project struct {
	UUID        string  `json:"uuid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// CreateProjectRequest is the body of POST /projects (operationId create-project).
// The endpoint accepts exactly these fields.
type CreateProjectRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

// UpdateProjectRequest is the body of PATCH /projects/{uuid} (operationId update-project-by-uuid).
// Description is always sent: null clears it.
type UpdateProjectRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

// CreateProject creates a project and returns its uuid (the API returns only {"uuid": ...}).
func (c *Client) CreateProject(ctx context.Context, req CreateProjectRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/projects", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListProjects returns every project of the token's team (Coolify does not page the list).
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	var out []Project
	if err := c.do(ctx, http.MethodGet, "/projects", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetProject returns the project. A missing project is an *APIError with status 404.
func (c *Client) GetProject(ctx context.Context, uuid string) (*Project, error) {
	var out Project
	if err := c.do(ctx, http.MethodGet, "/projects/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateProject updates name and description of the project.
func (c *Client) UpdateProject(ctx context.Context, uuid string, req UpdateProjectRequest) error {
	return c.do(ctx, http.MethodPatch, "/projects/"+url.PathEscape(uuid), req, nil)
}

// DeleteProject deletes the project. Coolify refuses (400) while the project still has resources.
func (c *Client) DeleteProject(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/projects/"+url.PathEscape(uuid), nil, nil)
}
