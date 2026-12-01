package client

import (
	"context"
	"net/http"
)

// SecretManagerSource is the answer of GET /{resource_type}/{uuid}/secret-manager: the secret manager
// token linked to an application, service or database, and the settings of the link. The answer of
// PATCH has the same fields without linked and available_tokens.
type SecretManagerSource struct {
	Linked               bool    `json:"linked"`
	IntegrationTokenUUID *string `json:"integration_token_uuid"`
	Provider             *string `json:"provider"`
	// Settings has the keys of the provider: Doppler project, config; Infisical project_id,
	// environment, secret_path; Vault mount, path. Null without settings.
	Settings map[string]any `json:"settings"`
	// AvailableTokens are the team's secret manager tokens that can be linked (only the linked one
	// when the user cannot use the team's credentials).
	AvailableTokens []SecretManagerToken `json:"available_tokens"`
}

// SecretManagerToken is an item of SecretManagerSource.AvailableTokens.
type SecretManagerToken struct {
	UUID     string `json:"uuid"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

// SetSecretManagerSourceRequest is the body of PATCH /{resource_type}/{uuid}/secret-manager
// (operationId set-secret-manager-source). Coolify replaces the token and all settings of the link:
// settings that are not sent are removed.
type SetSecretManagerSourceRequest struct {
	IntegrationTokenUUID string            `json:"integration_token_uuid"`
	Settings             map[string]string `json:"settings,omitempty"`
}

const secretManagerPath = "/secret-manager"

// GetSecretManagerSource returns the secret manager source of the parent (e.g. "/applications/<uuid>").
// A missing parent is an *APIError with status 404; a parent without a source answers linked false.
func (c *Client) GetSecretManagerSource(ctx context.Context, parent string) (*SecretManagerSource, error) {
	var out SecretManagerSource
	if err := c.do(ctx, http.MethodGet, parent+secretManagerPath, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetSecretManagerSource links the token to the parent, or changes the token or the settings of the
// link, and returns the link (200). Coolify does not call the secret manager.
func (c *Client) SetSecretManagerSource(ctx context.Context, parent string, req SetSecretManagerSourceRequest) (*SecretManagerSource, error) {
	var out SecretManagerSource
	if err := c.do(ctx, http.MethodPatch, parent+secretManagerPath, req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemoveSecretManagerSource removes the link. A parent without a source answers 404.
func (c *Client) RemoveSecretManagerSource(ctx context.Context, parent string) error {
	return c.do(ctx, http.MethodDelete, parent+secretManagerPath, nil, nil)
}

// ListSecretManagerKeys returns the sorted key names of the secrets in the linked source (never the
// values). Coolify fetches them from the secret manager, so it needs the write ability; 400 when the
// secret manager fails, 404 when the parent has no source.
func (c *Client) ListSecretManagerKeys(ctx context.Context, parent string) ([]string, error) {
	var out struct {
		Keys []string `json:"keys"`
	}
	if err := c.do(ctx, http.MethodGet, parent+secretManagerPath+"/keys", nil, &out); err != nil {
		return nil, err
	}
	return out.Keys, nil
}
