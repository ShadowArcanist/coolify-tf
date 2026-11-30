resource "coolify_redis" "cache" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name  = "cache"
  image = "redis:7.4-alpine"

  # Reachable from outside the server on port 6380.
  is_public   = true
  public_port = 6380
}
