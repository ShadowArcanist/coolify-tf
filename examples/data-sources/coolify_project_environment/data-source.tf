# The production environment that Coolify creates in every project.
data "coolify_project_environment" "production" {
  project_uuid = data.coolify_project.shop.uuid
  name         = "production"
}
