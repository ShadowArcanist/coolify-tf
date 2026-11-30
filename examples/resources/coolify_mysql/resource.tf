variable "root_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_mysql" "main" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name           = "main-mysql"
  mysql_user     = "app"
  mysql_database = "app"

  mysql_root_password_wo         = var.root_password
  mysql_root_password_wo_version = 1
}
