# Back up the uploads volume now:
#   terraform apply -invoke=action.coolify_run_storage_backup.uploads
action "coolify_run_storage_backup" "uploads" {
  config {
    application_uuid = coolify_application.web.uuid
    storage_uuid     = coolify_application_storage.uploads.uuid
  }
}
