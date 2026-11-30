resource "coolify_service_env" "example" {
  service_uuid = coolify_service.analytics.uuid
  key          = "DISABLE_REGISTRATION"
  value        = "true"
}
