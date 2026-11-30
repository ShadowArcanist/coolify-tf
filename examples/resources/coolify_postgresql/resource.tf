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
}
