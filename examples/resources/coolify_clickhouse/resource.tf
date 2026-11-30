variable "root_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_clickhouse" "main" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name                  = "main-clickhouse"
  clickhouse_admin_user = "admin"

  clickhouse_admin_password_wo         = var.root_password
  clickhouse_admin_password_wo_version = 1
}
