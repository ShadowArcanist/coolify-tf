# Runs every day in the container of the Compose service "app". An enabled task needs a token
# with the deploy permission.
resource "coolify_service_scheduled_task" "example" {
  service_uuid = coolify_service.analytics.uuid
  name         = "Prune old events"
  command      = "node scripts/prune.js"
  frequency    = "daily"
  container    = "app"
}
