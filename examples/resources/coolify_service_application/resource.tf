# The service has the container "web" in its Compose file; its URL is set with urls of
# coolify_service. Settings that are not configured keep the value that Coolify has.
resource "coolify_service_application" "web" {
  service_uuid = coolify_service.app.uuid
  name         = "web"

  human_name          = "Web"
  exclude_from_status = false
  is_gzip_enabled     = true
  redirect            = "both"
  max_restart_count   = 5

  # Search engines leave out the URL of the container.
  noindex_domains = [coolify_service.app.urls["web"]]
}
