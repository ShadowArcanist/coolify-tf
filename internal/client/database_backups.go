package client

import (
	"context"
	"net/http"
	"net/url"
)

// DatabaseBackup is a scheduled backup of a database, as GET /databases/{uuid}/backups lists it
// (DatabasesController::database_backup_details_uuid). The list also has the executions of each
// backup; the provider does not decode them.
type DatabaseBackup struct {
	UUID               string  `json:"uuid"`
	Enabled            bool    `json:"enabled"`
	Frequency          string  `json:"frequency"`
	SaveS3             bool    `json:"save_s3"`
	DisableLocalBackup bool    `json:"disable_local_backup"`
	DatabasesToBackup  *string `json:"databases_to_backup"`
	DumpAll            bool    `json:"dump_all"`
	// S3StorageUUID is the primary S3 destination, S3StorageUUIDs every destination (primary first).
	S3StorageUUID                 *string  `json:"s3_storage_uuid"`
	S3StorageUUIDs                []string `json:"s3_storage_uuids"`
	RetentionAmountLocally        int64    `json:"database_backup_retention_amount_locally"`
	RetentionDaysLocally          int64    `json:"database_backup_retention_days_locally"`
	RetentionMaxStorageLocally    float64  `json:"database_backup_retention_max_storage_locally"`
	RetentionAmountS3             int64    `json:"database_backup_retention_amount_s3"`
	RetentionDaysS3               int64    `json:"database_backup_retention_days_s3"`
	RetentionMaxStorageS3         float64  `json:"database_backup_retention_max_storage_s3"`
	Timeout                       int64    `json:"timeout"`
	MissingBackupNotificationDays int64    `json:"missing_backup_notification_days"`
}

// DatabaseBackupRequest is the body of create and update (operationIds create-database-backup,
// update-database-backup): both accept the same fields. backup_now (an action that needs the
// deploy ability) is left out. A non-nil empty S3StorageUUIDs removes every S3 destination.
type DatabaseBackupRequest struct {
	Frequency                     *string   `json:"frequency,omitempty"`
	Enabled                       *bool     `json:"enabled,omitempty"`
	SaveS3                        *bool     `json:"save_s3,omitempty"`
	DisableLocalBackup            *bool     `json:"disable_local_backup,omitempty"`
	S3StorageUUID                 *string   `json:"s3_storage_uuid,omitempty"`
	S3StorageUUIDs                *[]string `json:"s3_storage_uuids,omitempty"`
	DatabasesToBackup             *string   `json:"databases_to_backup,omitempty"`
	DumpAll                       *bool     `json:"dump_all,omitempty"`
	RetentionAmountLocally        *int64    `json:"database_backup_retention_amount_locally,omitempty"`
	RetentionDaysLocally          *int64    `json:"database_backup_retention_days_locally,omitempty"`
	RetentionMaxStorageLocally    *float64  `json:"database_backup_retention_max_storage_locally,omitempty"`
	RetentionAmountS3             *int64    `json:"database_backup_retention_amount_s3,omitempty"`
	RetentionDaysS3               *int64    `json:"database_backup_retention_days_s3,omitempty"`
	RetentionMaxStorageS3         *float64  `json:"database_backup_retention_max_storage_s3,omitempty"`
	Timeout                       *int64    `json:"timeout,omitempty"`
	MissingBackupNotificationDays *int64    `json:"missing_backup_notification_days,omitempty"`
}

func databaseBackupsPath(databaseUUID string) string {
	return "/databases/" + url.PathEscape(databaseUUID) + "/backups"
}

// ListDatabaseBackups returns the scheduled backups of the database. There is no GET of one
// backup. 404 "Database not found." when the database is gone.
func (c *Client) ListDatabaseBackups(ctx context.Context, databaseUUID string) ([]DatabaseBackup, error) {
	var out []DatabaseBackup
	if err := c.do(ctx, http.MethodGet, databaseBackupsPath(databaseUUID), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateDatabaseBackup creates a scheduled backup and returns its uuid (201 {uuid, message}).
// 422 "Scheduled backups are not supported for this database type." for Redis, KeyDB and
// Dragonfly.
func (c *Client) CreateDatabaseBackup(ctx context.Context, databaseUUID string, req DatabaseBackupRequest) (string, error) {
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := c.do(ctx, http.MethodPost, databaseBackupsPath(databaseUUID), req, &out); err != nil {
		return "", err
	}
	return out.UUID, nil
}

// UpdateDatabaseBackup changes the sent fields of the backup. It answers only a message.
func (c *Client) UpdateDatabaseBackup(ctx context.Context, databaseUUID, uuid string, req DatabaseBackupRequest) error {
	return c.do(ctx, http.MethodPatch, databaseBackupsPath(databaseUUID)+"/"+url.PathEscape(uuid), req, nil)
}

// DeleteDatabaseBackup deletes the backup schedule, its executions and their local backup files.
// The copies in S3 stay unless deleteS3 (sent only when true; Coolify's default is false). 404
// "Backup configuration not found." when it is gone.
func (c *Client) DeleteDatabaseBackup(ctx context.Context, databaseUUID, uuid string, deleteS3 bool) error {
	p := databaseBackupsPath(databaseUUID) + "/" + url.PathEscape(uuid)
	if deleteS3 {
		p += "?delete_s3=true"
	}
	return c.do(ctx, http.MethodDelete, p, nil, nil)
}
