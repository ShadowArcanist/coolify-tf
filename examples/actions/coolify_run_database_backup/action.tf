# Back up the database now, e.g. before a migration:
#   terraform apply -invoke=action.coolify_run_database_backup.nightly
action "coolify_run_database_backup" "nightly" {
  config {
    database_uuid = coolify_postgresql.app.uuid
    backup_uuid   = coolify_database_backup.nightly.uuid
  }
}
