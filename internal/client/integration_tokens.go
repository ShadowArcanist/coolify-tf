package client

import (
	"context"
	"net/http"
	"net/url"
)

// IntegrationToken is the answer of GET /security/integration-tokens/{uuid}: a token of a DNS
// provider (cloudflare) or a secret manager (doppler, infisical, vault). Coolify never returns the
// secret nor the provider settings (metadata), only the fields of tokenData().
type IntegrationToken struct {
	UUID         string   `json:"uuid"`
	Name         string   `json:"name"`
	Provider     string   `json:"provider"`
	Capabilities []string `json:"capabilities"`
	// AutomaticDNS and ProxiedDNS are only in the answer of a Cloudflare token.
	AutomaticDNS *bool `json:"automatic_dns"`
	ProxiedDNS   *bool `json:"proxied_dns"`
}

// CreateIntegrationTokenRequest is the body of POST /security/integration-tokens (operationId
// create-secret-manager-integration-token). Coolify checks the token with the provider before it
// stores it. Metadata (base_url, client_id, namespace, timeout) is only for secret managers,
// automatic_dns and proxied_dns only for Cloudflare.
type CreateIntegrationTokenRequest struct {
	Provider     string         `json:"provider"`
	Name         string         `json:"name"`
	Token        string         `json:"token"`
	Capabilities []string       `json:"capabilities,omitempty"`
	AutomaticDNS *bool          `json:"automatic_dns,omitempty"`
	ProxiedDNS   *bool          `json:"proxied_dns,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}

// UpdateIntegrationTokenRequest is the body of PATCH /security/integration-tokens/{uuid}
// (operationId update-integration-token-by-uuid). Omitted fields keep their value. Coolify merges
// Metadata into the stored settings: a null value removes a setting.
type UpdateIntegrationTokenRequest struct {
	Name         *string        `json:"name,omitempty"`
	Token        *string        `json:"token,omitempty"`
	Capabilities []string       `json:"capabilities,omitempty"`
	AutomaticDNS *bool          `json:"automatic_dns,omitempty"`
	ProxiedDNS   *bool          `json:"proxied_dns,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}

// CreateIntegrationToken creates an integration token and returns its uuid (the API returns only
// {"uuid": ...}).
func (c *Client) CreateIntegrationToken(ctx context.Context, req CreateIntegrationTokenRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/security/integration-tokens", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListIntegrationTokens returns every integration token of the token's team.
func (c *Client) ListIntegrationTokens(ctx context.Context) ([]IntegrationToken, error) {
	var out []IntegrationToken
	if err := c.do(ctx, http.MethodGet, "/security/integration-tokens", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetIntegrationToken returns the integration token. A missing token is an *APIError with status 404.
func (c *Client) GetIntegrationToken(ctx context.Context, uuid string) (*IntegrationToken, error) {
	var out IntegrationToken
	if err := c.do(ctx, http.MethodGet, "/security/integration-tokens/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateIntegrationToken changes the fields that are set in req and returns the token (200).
func (c *Client) UpdateIntegrationToken(ctx context.Context, uuid string, req UpdateIntegrationTokenRequest) (*IntegrationToken, error) {
	var out IntegrationToken
	if err := c.do(ctx, http.MethodPatch, "/security/integration-tokens/"+url.PathEscape(uuid), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteIntegrationToken deletes the integration token. Coolify answers 409 while a resource uses
// it as secret manager source or it manages DNS records.
func (c *Client) DeleteIntegrationToken(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/security/integration-tokens/"+url.PathEscape(uuid), nil, nil)
}
