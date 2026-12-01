package client

import (
	"context"
	"net/http"
)

// Storage is a persistent volume or a file mount in the list of GET /<kind>/{uuid}/storages. The
// content of a file is hidden from tokens without read:sensitive, so it is not decoded.
type Storage struct {
	UUID      string `json:"uuid"`
	MountPath string `json:"mount_path"`
	// Name is the Docker volume of a persistent storage: "<parent uuid>-<name>" when the API made it.
	Name *string `json:"name"`
	// FsPath, IsDirectory and IsHostFile are of file mounts: the path on the server (absolute).
	FsPath      *string `json:"fs_path"`
	IsDirectory bool    `json:"is_directory"`
	IsHostFile  bool    `json:"is_host_file"`
	// IsPreviewSuffixEnabled is null for old rows; Coolify then adds the suffix.
	IsPreviewSuffixEnabled *bool `json:"is_preview_suffix_enabled"`
	// ResourceUUID is the container of a service that has the storage (services only).
	ResourceUUID string `json:"resource_uuid"`
}

// Storages is the answer of GET /<kind>/{uuid}/storages: the two types in two lists.
type Storages struct {
	Persistent []Storage `json:"persistent_storages"`
	File       []Storage `json:"file_storages"`
}

// CreateStorageRequest is the body of POST /applications/{uuid}/storages and
// /databases/{uuid}/storages (operationIds create-storage-by-application-uuid,
// create-storage-by-database-uuid). Type is "persistent" (Name) or "file" (the other fields).
type CreateStorageRequest struct {
	Type        string  `json:"type"`
	Name        *string `json:"name,omitempty"`
	MountPath   string  `json:"mount_path"`
	Content     *string `json:"content,omitempty"`
	IsDirectory *bool   `json:"is_directory,omitempty"`
	IsHostFile  *bool   `json:"is_host_file,omitempty"`
	FsPath      *string `json:"fs_path,omitempty"`
}

// CreateServiceStorageRequest is the body of POST /services/{uuid}/storages (operationId
// create-storage-by-service-uuid): the storage belongs to the container ResourceUUID.
type CreateServiceStorageRequest struct {
	CreateStorageRequest
	ResourceUUID string `json:"resource_uuid"`
}

// UpdateStorageRequest is the body of PATCH /<kind>/{uuid}/storages (operationIds
// update-storage-by-application-uuid, ...). There is no storage id in the path: Coolify finds the
// storage by UUID in the list of Type.
type UpdateStorageRequest struct {
	UUID                   string  `json:"uuid"`
	Type                   string  `json:"type"`
	IsPreviewSuffixEnabled *bool   `json:"is_preview_suffix_enabled,omitempty"`
	Name                   *string `json:"name,omitempty"`
	MountPath              *string `json:"mount_path,omitempty"`
	Content                *string `json:"content,omitempty"`
}

// CreateStorage creates a storage in the list at path (e.g. /applications/{uuid}/storages) and
// returns its uuid. req is a CreateStorageRequest or a CreateServiceStorageRequest.
func (c *Client) CreateStorage(ctx context.Context, path string, req any) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, path, req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// ListStorages returns the storages of the list at path.
func (c *Client) ListStorages(ctx context.Context, path string) (*Storages, error) {
	var out Storages
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateStorage changes the storage req.UUID in the list at path.
func (c *Client) UpdateStorage(ctx context.Context, path string, req UpdateStorageRequest) error {
	return c.do(ctx, http.MethodPatch, path, req, nil)
}

// DeleteStorage deletes the storage at path (.../storages/{storage_uuid}). Coolify also deletes a
// file mount's file or directory on the server when it is inside the resource directory.
func (c *Client) DeleteStorage(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// StorageBackupRequest is the body of PUT /<kind>/{uuid}/storages/{storage_uuid}/backups
// (operationIds set-application-storage-backup-schedule, ...): it creates or replaces the backup
// schedule of a persistent volume or a directory. Every field is sent: Coolify resets a missing one
// to its default. StopDuringBackup needs a token with the deploy permission.
type StorageBackupRequest struct {
	Frequency                     string   `json:"frequency"`
	Enabled                       bool     `json:"enabled"`
	SaveS3                        bool     `json:"save_s3"`
	DisableLocalBackup            bool     `json:"disable_local_backup"`
	StopDuringBackup              bool     `json:"stop_during_backup"`
	S3StorageUUIDs                []string `json:"s3_storage_uuids,omitempty"` // the first is the primary destination
	RetentionAmountLocally        int64    `json:"retention_amount_locally"`
	RetentionDaysLocally          int64    `json:"retention_days_locally"`
	RetentionMaxStorageLocally    float64  `json:"retention_max_storage_locally"`
	RetentionAmountS3             int64    `json:"retention_amount_s3"`
	RetentionDaysS3               int64    `json:"retention_days_s3"`
	RetentionMaxStorageS3         float64  `json:"retention_max_storage_s3"`
	Timeout                       int64    `json:"timeout"`
	MissingBackupNotificationDays int64    `json:"missing_backup_notification_days"`
}

// SetStorageBackup creates or replaces the backup schedule at path
// (.../storages/{storage_uuid}/backups) and returns its uuid. Coolify has no API to read a schedule.
func (c *Client) SetStorageBackup(ctx context.Context, path string, req StorageBackupRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPut, path, req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// DeleteStorageBackup deletes the backup schedule at path and its local and S3 archives. 409 while a
// backup or a recovery runs.
func (c *Client) DeleteStorageBackup(ctx context.Context, path string) error {
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}
