resource "coolify_project" "example" {
  name = "my-project"
}

resource "coolify_project_environment" "staging" {
  project_uuid = coolify_project.example.uuid
  name         = "staging"
  description  = "Managed by Terraform"
}
