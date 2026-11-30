package client

import (
	"context"
	"encoding/json"
	"net/http"
)

// EnvVar is an environment variable in the list of an application, a database, a service or a
// shared scope (team, project, environment, server). Resource variables have a uuid, shared ones
// an integer id. The value is hidden from tokens without read:sensitive (and always after
// is_shown_once), so it is not decoded.
type EnvVar struct {
	ID          int64   `json:"id"`
	UUID        string  `json:"uuid"`
	Key         string  `json:"key"`
	Comment     *string `json:"comment"`
	IsPreview   bool    `json:"is_preview"`
	IsLiteral   bool    `json:"is_literal"`
	IsMultiline bool    `json:"is_multiline"`
	IsShownOnce bool    `json:"is_shown_once"`
	IsRuntime   bool    `json:"is_runtime"`
	IsBuildtime bool    `json:"is_buildtime"`
}

// EnvRequest is the body of create and update of database, service and shared variables
// (operationIds create-env-by-database-uuid, update-team-shared-env, ...). Nil pointers are not
// sent: Coolify keeps its value (on create, its default).
type EnvRequest struct {
	Key         *string `json:"key,omitempty"`
	Value       *string `json:"value,omitempty"`
	IsLiteral   *bool   `json:"is_literal,omitempty"`
	IsMultiline *bool   `json:"is_multiline,omitempty"`
	IsShownOnce *bool   `json:"is_shown_once,omitempty"`
	Comment     *string `json:"comment,omitempty"`
}

// ApplicationEnvRequest is the body of create and update of application variables (operationIds
// create-env-by-application-uuid, update-env-by-application-uuid). Update finds the variable by
// Key and IsPreview.
type ApplicationEnvRequest struct {
	EnvRequest
	IsPreview   *bool `json:"is_preview,omitempty"`
	IsRuntime   *bool `json:"is_runtime,omitempty"`
	IsBuildtime *bool `json:"is_buildtime,omitempty"`
}

// CreateEnv creates a variable in the list at path (e.g. /applications/{uuid}/envs) and returns
// its uuid (resource variables) or id (shared variables). req is an EnvRequest or an
// ApplicationEnvRequest. 409 when the key exists.
func (c *Client) CreateEnv(ctx context.Context, path string, req any) (uuid string, id int64, err error) {
	var out struct {
		UUID string          `json:"uuid"`
		ID   json.RawMessage `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return "", 0, err
	}
	_ = json.Unmarshal(out.ID, &id) // absent for resource variables
	return out.UUID, id, nil
}

// ListEnvs returns the variables of the list at path.
func (c *Client) ListEnvs(ctx context.Context, path string) ([]EnvVar, error) {
	var out []EnvVar
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateEnv changes a variable: path is the list (resource variables, found by key) or the
// variable itself (shared variables, .../envs/{id}).
func (c *Client) UpdateEnv(ctx context.Context, path string, req any) error {
	return c.do(ctx, http.MethodPatch, path, req, nil)
}

// DeleteEnv deletes the variable at path (.../envs/{uuid} or .../envs/{id}).
func (c *Client) DeleteEnv(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
