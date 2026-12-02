package client

import (
	"context"
	"net/http"
	"net/url"
)

// PrivateKey is the answer of GET /security/keys/{uuid}. The key itself is not decoded:
// Coolify sends it only to tokens that may read secrets, and it stores the key reformatted
// (trimmed, with one final newline), so the provider keeps the key from the configuration.
type PrivateKey struct {
	UUID        string  `json:"uuid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	// PublicKey is the OpenSSH public key of the private key, without a comment.
	PublicKey string `json:"public_key"`
	// Fingerprint is the SHA-256 fingerprint of the public key (base64, no padding).
	Fingerprint *string `json:"fingerprint"`
	// IsGitRelated is true for the key of a Git source (e.g. a GitHub App). Read only.
	IsGitRelated bool `json:"is_git_related"`
}

// CreatePrivateKeyRequest is the body of POST /security/keys (operationId create-private-key).
// Coolify names the key randomly and sets the description "Created by Coolify via API" when
// they are missing.
type CreatePrivateKeyRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	PrivateKey  string  `json:"private_key"`
}

// UpdatePrivateKeyRequest is the body of PATCH /security/keys/{uuid} (operationId
// update-private-key). Coolify changes only the fields that are sent.
type UpdatePrivateKeyRequest struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
	PrivateKey  *string `json:"private_key,omitempty"`
}

// CreatePrivateKey stores a private key and returns its uuid (the API returns only {"uuid": ...}).
func (c *Client) CreatePrivateKey(ctx context.Context, req CreatePrivateKeyRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/security/keys", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListPrivateKeys returns every private key of the token's team, without the keys themselves.
func (c *Client) ListPrivateKeys(ctx context.Context) ([]PrivateKey, error) {
	var out []PrivateKey
	if err := c.do(ctx, http.MethodGet, "/security/keys", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetPrivateKey returns the private key. A missing key is an *APIError with status 404.
func (c *Client) GetPrivateKey(ctx context.Context, uuid string) (*PrivateKey, error) {
	var out PrivateKey
	if err := c.do(ctx, http.MethodGet, "/security/keys/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdatePrivateKey changes the name, the description and, when set, the key itself.
func (c *Client) UpdatePrivateKey(ctx context.Context, uuid string, req UpdatePrivateKeyRequest) error {
	return c.do(ctx, http.MethodPatch, "/security/keys/"+url.PathEscape(uuid), req, nil)
}

// DeletePrivateKey deletes the private key. Coolify refuses (422) while a server, an
// application, a git app or an S3 storage uses it.
func (c *Client) DeletePrivateKey(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/security/keys/"+url.PathEscape(uuid), nil, nil)
}
