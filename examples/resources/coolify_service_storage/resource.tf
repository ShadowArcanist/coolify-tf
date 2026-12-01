# A directory for the first container of the service, in the service's directory on the server
# (/data/coolify/services/<uuid>/data).
resource "coolify_service_storage" "data" {
  service_uuid  = coolify_service.analytics.uuid
  resource_uuid = coolify_service.analytics.applications[0].uuid
  type          = "file"
  is_directory  = true
  fs_path       = "data"
  mount_path    = "/data"
}
