# Back up the uploads volume every night, keep 14 local backups and upload them to S3.
resource "coolify_application_storage_backup" "uploads" {
  application_uuid         = coolify_application.web.uuid
  storage_uuid             = coolify_application_storage.uploads.uuid
  frequency                = "0 2 * * *"
  retention_amount_locally = 14
  save_s3                  = true
  s3_storage_uuids         = [coolify_s3_storage.backups.uuid]
}
