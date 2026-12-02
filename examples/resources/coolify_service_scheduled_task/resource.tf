# Runs every day in the database container of the Compose service "postgresql" (the umami template
# of coolify_service). An enabled task needs a token with the deploy permission.
resource "coolify_service_scheduled_task" "example" {
  service_uuid = coolify_service.analytics.uuid
  name         = "Vacuum database"
  command      = "vacuumdb --all --analyze --username \"$POSTGRES_USER\""
  frequency    = "daily"
  container    = "postgresql"
}
