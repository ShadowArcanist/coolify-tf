resource "coolify_project_environment_env" "example" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = coolify_project_environment.staging.uuid
  key              = "LOG_LEVEL"
  value            = "debug"
}
