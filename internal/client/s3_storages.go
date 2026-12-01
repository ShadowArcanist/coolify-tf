package client

import (
	"context"
	"net/http"
	"net/url"
)

// S3Storage is the answer of GET /s3-storages/{uuid}: a backup storage of type s3, sftp, ftps or
// webdav. Coolify returns key and secret only to tokens with read:sensitive; the provider never
// reads them back, so they are not decoded. Coolify before v4.7 has only s3 storages and answers
// without type, skip_tls_verification and private_key_uuid.
type S3Storage struct {
	UUID string `json:"uuid"`
	// Type is "s3" also when Coolify before v4.7 answers without it (GetS3Storage).
	Type        string  `json:"type"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Endpoint    string  `json:"endpoint"`
	// Bucket is null for the types other than s3.
	Bucket *string `json:"bucket"`
	// Region is "us-east-1" (a placeholder) for the types other than s3.
	Region               *string `json:"region"`
	UsePathStyleEndpoint bool    `json:"use_path_style_endpoint"`
	SkipTLSVerification  bool    `json:"skip_tls_verification"`
	// PrivateKeyUUID is only in the answer for sftp: null with a password login.
	PrivateKeyUUID *string `json:"private_key_uuid"`
	IsUsable       bool    `json:"is_usable"`
}

// CreateS3StorageRequest is the body of POST /s3-storages (operationId create-s3-storage).
// Coolify accepts only the fields of the type: bucket, region, use_path_style_endpoint and
// skip_tls_verification for s3, private_key_uuid for sftp. Coolify before v4.7 refuses type,
// skip_tls_verification and private_key_uuid ("This field is not allowed."), so the provider
// sends them only when they are not the default: a missing type is s3 and a missing
// skip_tls_verification is false at every version.
type CreateS3StorageRequest struct {
	Type                 string  `json:"type,omitempty"`
	Name                 string  `json:"name"`
	Description          *string `json:"description,omitempty"`
	Endpoint             string  `json:"endpoint"`
	Bucket               *string `json:"bucket,omitempty"`
	Region               *string `json:"region,omitempty"`
	UsePathStyleEndpoint *bool   `json:"use_path_style_endpoint,omitempty"`
	SkipTLSVerification  *bool   `json:"skip_tls_verification,omitempty"`
	Key                  string  `json:"key"`
	Secret               *string `json:"secret,omitempty"`
	PrivateKeyUUID       *string `json:"private_key_uuid,omitempty"`
	IsUsable             *bool   `json:"is_usable,omitempty"`
}

// UpdateS3StorageRequest is the body of PATCH /s3-storages/{uuid} (operationId
// update-s3-storage-by-uuid). Coolify changes only the fields that are sent; description is
// always sent (null clears it). IsUsable comes after Endpoint: a new sftp host makes Coolify
// set is_usable to false, and a later is_usable in the body wins.
type UpdateS3StorageRequest struct {
	Name                 string  `json:"name"`
	Description          *string `json:"description"`
	Endpoint             *string `json:"endpoint,omitempty"`
	Bucket               *string `json:"bucket,omitempty"`
	Region               *string `json:"region,omitempty"`
	UsePathStyleEndpoint *bool   `json:"use_path_style_endpoint,omitempty"`
	SkipTLSVerification  *bool   `json:"skip_tls_verification,omitempty"`
	Key                  *string `json:"key,omitempty"`
	Secret               *string `json:"secret,omitempty"`
	PrivateKeyUUID       *string `json:"private_key_uuid,omitempty"`
	IsUsable             *bool   `json:"is_usable,omitempty"`
}

// CreateS3Storage creates a backup storage and returns its uuid (the API returns only {"uuid": ...}).
func (c *Client) CreateS3Storage(ctx context.Context, req CreateS3StorageRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, "/s3-storages", req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListS3Storages returns every backup storage of the token's team.
func (c *Client) ListS3Storages(ctx context.Context) ([]S3Storage, error) {
	var out []S3Storage
	if err := c.do(ctx, http.MethodGet, "/s3-storages", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetS3Storage returns the backup storage. A missing storage is an *APIError with status 404.
func (c *Client) GetS3Storage(ctx context.Context, uuid string) (*S3Storage, error) {
	var out S3Storage
	if err := c.do(ctx, http.MethodGet, "/s3-storages/"+url.PathEscape(uuid), nil, &out); err != nil {
		return nil, err
	}
	if out.Type == "" {
		out.Type = "s3" // Coolify before v4.7 has no type.
	}
	return &out, nil
}

// UpdateS3Storage changes the fields that are set in req.
func (c *Client) UpdateS3Storage(ctx context.Context, uuid string, req UpdateS3StorageRequest) error {
	return c.do(ctx, http.MethodPatch, "/s3-storages/"+url.PathEscape(uuid), req, nil)
}

// DeleteS3Storage deletes the backup storage. Coolify first removes it from every backup
// schedule that uses it; it never refuses because of them.
func (c *Client) DeleteS3Storage(ctx context.Context, uuid string) error {
	return c.do(ctx, http.MethodDelete, "/s3-storages/"+url.PathEscape(uuid), nil, nil)
}
