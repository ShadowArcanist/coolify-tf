# Back up a directory of the service every day.
resource "coolify_service_storage_backup" "data" {
  service_uuid = coolify_service.analytics.uuid
  storage_uuid = coolify_service_storage.data.uuid
  frequency    = "daily"
}
