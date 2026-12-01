# The key names in the service's secret manager source (never the values).
data "coolify_service_secret_manager_keys" "tools" {
  service_uuid = coolify_service_secret_manager.tools.service_uuid
}

output "secret_keys" {
  value = data.coolify_service_secret_manager_keys.tools.keys
}
