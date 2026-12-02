# A nightly backup at 03:00 that Coolify uploads to S3. It keeps 7 backups on the server and
# 30 days of backups in S3.
resource "coolify_database_backup" "nightly" {
  database_uuid   = coolify_postgresql.app.uuid
  frequency       = "0 3 * * *"
  save_s3         = true
  s3_storage_uuid = coolify_s3_storage.backups.uuid

  database_backup_retention_amount_locally = 7
  database_backup_retention_days_s3        = 30
}

# A weekly backup of two databases to two S3 storages; the backup files are deleted from the
# server after the upload.
resource "coolify_database_backup" "weekly" {
  database_uuid        = coolify_postgresql.app.uuid
  frequency            = "weekly"
  databases_to_backup  = "app,analytics"
  save_s3              = true
  s3_storage_uuids     = [coolify_s3_storage.backups.uuid, coolify_s3_storage.offsite.uuid]
  s3_storage_uuid      = coolify_s3_storage.backups.uuid # the primary storage
  disable_local_backup = true

  # A destroy also deletes the backup files in S3 (default: keep them).
  delete_s3 = true
}
