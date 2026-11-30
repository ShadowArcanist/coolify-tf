variable "root_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_mongodb" "main" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name                       = "main-mongodb"
  mongo_initdb_root_username = "admin"
  mongo_initdb_database      = "app"

  mongo_initdb_root_password_wo         = var.root_password
  mongo_initdb_root_password_wo_version = 1
}
