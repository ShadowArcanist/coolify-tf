resource "coolify_sqlite" "main" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name             = "main-sqlite"
  sqlite_databases = "app.db"
}
