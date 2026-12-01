# A service made in the Coolify UI.
data "coolify_service" "analytics" {
  name = "plausible"
}

output "analytics_urls" {
  value = [for app in data.coolify_service.analytics.applications : app.fqdn]
}
