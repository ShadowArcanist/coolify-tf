# Back up the archive volume of the database once a week.
resource "coolify_database_storage_backup" "archive" {
  database_uuid = coolify_postgresql.main.uuid
  storage_uuid  = coolify_database_storage.archive.uuid
  frequency     = "weekly"
}
