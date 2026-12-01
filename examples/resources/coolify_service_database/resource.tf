# The service has the database container "db" in its Compose file. Settings that are not
# configured keep the value that Coolify has.
resource "coolify_service_database" "db" {
  service_uuid = coolify_service.app.uuid
  name         = "db"

  human_name          = "Database"
  exclude_from_status = false
  # Making it public needs a token with the deploy permission.
  is_public   = true
  public_port = 54321
}
