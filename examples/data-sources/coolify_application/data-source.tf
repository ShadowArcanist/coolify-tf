# An application made in the Coolify UI.
data "coolify_application" "web" {
  name = "web"
}

output "web_domains" {
  value = data.coolify_application.web.domains
}
