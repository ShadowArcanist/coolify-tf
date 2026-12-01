variable "db_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_postgresql" "main" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name        = "main-db"
  image       = "postgres:17-alpine"
  postgres_db = "app"

  # Write-only: Terraform never stores the password. Change the version to send a new one.
  postgres_password_wo         = var.db_password
  postgres_password_wo_version = 1

  limits = {
    memory = "1g"
  }

  health_check_interval = 30

  # A destroy keeps the volumes with the data unless this is true (set it and apply first).
  delete_volumes = false
}

# The connection URL with the password; null unless the token has read:sensitive.
output "main_db_url" {
  value     = coolify_postgresql.main.internal_db_url
  sensitive = true
}
