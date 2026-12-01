package client

import (
	"context"
	"net/http"
	"net/url"
)

// CloudProviders are the clouds that Coolify accepts for a cloud token
// (CloudProviderTokensController::store, `in:hetzner,digitalocean,vultr,hostinger`).
var CloudProviders = []string{"hetzner", "digitalocean", "vultr", "hostinger"}

// CloudToken is the answer of GET /cloud-tokens/{uuid}. The token itself is not decoded: Coolify
// sends it only to tokens that may read secrets, so the provider keeps it from the configuration.
type CloudToken struct {
	UUID     string `json:"uuid"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

// CreateCloudTokenRequest is the body of POST /cloud-tokens (operationId create-cloud-token).
// Coolify checks the token with the cloud's API before it stores it (400 when the cloud refuses it).
type CreateCloudTokenRequest struct {
	Provider string `json:"provider"`
	Token    string `json:"token"`
	Name     string `json:"name"`
}

// UpdateCloudTokenRequest is the body of PATCH /cloud-tokens/{uuid} (operationId
// update-cloud-token-by-uuid): only the name can change, and it is required.
type UpdateCloudTokenRequest struct {
	Name string `json:"name"`
}

// CreateCloudToken stores a cloud token and returns its uuid (the API returns only {"uuid": ...}).
func (c *Client) CreateCloudToken(ctx context.Context, req CreateCloudTokenRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/cloud-tokens", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListCloudTokens returns every cloud token of the token's team, without the tokens themselves.
func (c *Client) ListCloudTokens(ctx context.Context) ([]CloudToken, error) {
	var out []CloudToken
	if err := c.do(ctx, http.MethodGet, "/cloud-tokens", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetCloudToken returns the cloud token. A missing token is an *APIError with status 404.
func (c *Client) GetCloudToken(ctx context.Context, uuid string) (*CloudToken, error) {
	var out CloudToken
	if err := c.do(ctx, http.MethodGet, "/cloud-tokens/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateCloudToken renames the cloud token (Coolify answers only {"uuid": ...}).
func (c *Client) UpdateCloudToken(ctx context.Context, uuid string, req UpdateCloudTokenRequest) error {
	return c.do(ctx, http.MethodPatch, "/cloud-tokens/"+url.PathEscape(uuid), req, nil)
}

// DeleteCloudToken deletes the cloud token. Coolify refuses (400) while a server uses it.
func (c *Client) DeleteCloudToken(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/cloud-tokens/"+url.PathEscape(uuid), nil, nil)
}

// CloudInitScript is a cloud-init script of the token's team. The script itself is not decoded:
// Coolify sends it only to tokens that may read secrets.
type CloudInitScript struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// CreateCloudInitScriptRequest is the body of POST /cloud-init-scripts (operationId
// create-cloud-init-script).
type CreateCloudInitScriptRequest struct {
	Name   string `json:"name"`
	Script string `json:"script"`
}

// UpdateCloudInitScriptRequest is the body of PATCH /cloud-init-scripts/{uuid} (operationId
// update-cloud-init-script-by-uuid). Coolify changes only the fields that are sent.
type UpdateCloudInitScriptRequest struct {
	Name   string  `json:"name"`
	Script *string `json:"script,omitempty"`
}

// CreateCloudInitScript stores a cloud-init script and returns it (201).
func (c *Client) CreateCloudInitScript(ctx context.Context, req CreateCloudInitScriptRequest) (*CloudInitScript, error) {
	var out CloudInitScript
	if err := c.do(ctx, http.MethodPost, "/cloud-init-scripts", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListCloudInitScripts returns every cloud-init script of the token's team, without the scripts.
func (c *Client) ListCloudInitScripts(ctx context.Context) ([]CloudInitScript, error) {
	var out []CloudInitScript
	if err := c.do(ctx, http.MethodGet, "/cloud-init-scripts", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetCloudInitScript returns the cloud-init script. A missing script is an *APIError with status 404.
func (c *Client) GetCloudInitScript(ctx context.Context, uuid string) (*CloudInitScript, error) {
	var out CloudInitScript
	if err := c.do(ctx, http.MethodGet, "/cloud-init-scripts/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateCloudInitScript changes the cloud-init script and returns it.
func (c *Client) UpdateCloudInitScript(ctx context.Context, uuid string, req UpdateCloudInitScriptRequest) (*CloudInitScript, error) {
	var out CloudInitScript
	if err := c.do(ctx, http.MethodPatch, "/cloud-init-scripts/"+url.PathEscape(uuid), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteCloudInitScript deletes the cloud-init script.
func (c *Client) DeleteCloudInitScript(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/cloud-init-scripts/"+url.PathEscape(uuid), nil, nil)
}
