resource "coolify_database_env" "example" {
  database_uuid = coolify_postgresql.main.uuid
  key           = "TZ"
  value         = "Europe/Berlin"
}
