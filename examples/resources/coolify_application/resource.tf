data "coolify_server" "localhost" {
  name = "localhost"
}

data "coolify_project_environment" "production" {
  project_uuid = coolify_project.example.uuid
  name         = "production"
}

# A Docker image. Terraform creates and changes the application; deploy it in Coolify.
resource "coolify_application" "web" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  name          = "web"
  domains       = ["https://web.example.com"]
  ports_exposes = "80"

  docker_image = {
    image = "nginx"
    tag   = "1.27-alpine"
  }

  health_check = {
    enabled = true
    path    = "/"
  }

  limits = {
    memory = "256m"
  }
}

# A public git repository, built with Nixpacks.
resource "coolify_application" "docs" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  git_public = {
    repository = "https://github.com/coollabsio/coolify-examples"
    branch     = "main"
    build_pack = "nixpacks"
  }
}
