# A one-click template of Coolify.
resource "coolify_service" "analytics" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  type = "plausible"
  urls = {
    plausible = "https://analytics.example.com"
  }
}

# Your own Docker Compose file.
resource "coolify_service" "whoami" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name           = "whoami"
  docker_compose = <<-EOT
    services:
      whoami:
        image: 'traefik/whoami'
  EOT
  urls = {
    whoami = "https://whoami.example.com"
  }
}
