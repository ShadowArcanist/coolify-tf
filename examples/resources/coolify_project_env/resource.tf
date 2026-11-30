resource "coolify_project_env" "example" {
  project_uuid = coolify_project.example.uuid
  key          = "API_URL"
  value        = "https://api.example.com"
}
