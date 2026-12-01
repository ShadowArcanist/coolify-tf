# The key names in the database's secret manager source (never the values).
data "coolify_database_secret_manager_keys" "billing" {
  database_uuid = coolify_database_secret_manager.billing.database_uuid
}

output "secret_keys" {
  value = data.coolify_database_secret_manager_keys.billing.keys
}
