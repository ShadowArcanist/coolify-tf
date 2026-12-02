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
  ports_exposes = "80"
  tags          = ["production", "web"]

  # The staging URL goes to container port 8080 and stays out of search engines.
  domains         = ["https://web.example.com", "https://staging.example.com:8080"]
  noindex_domains = ["https://staging.example.com"]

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

  # Destroy also deletes the volumes (default: keep them, they hold the data).
  delete_volumes = true
}

# A public git repository, built with Nixpacks and served as a static site behind a password.
variable "docs_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_application" "docs" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  git_public = {
    repository = "https://github.com/coollabsio/coolify-examples"
    branch     = "main"
    build_pack = "nixpacks"
  }

  base_directory    = "/javascript/build-tools/vite/vanilla-js"
  build_command     = "npm run build"
  publish_directory = "/dist"
  is_static         = true
  is_spa            = true
  watch_paths       = ["javascript/build-tools/vite/vanilla-js/**"]

  is_http_basic_auth_enabled          = true
  http_basic_auth_username            = "team"
  http_basic_auth_password_wo         = var.docs_password
  http_basic_auth_password_wo_version = 1
}

# A Docker Compose file of a repository: each service gets its own domains (web1 on container
# port 80; web2 redirects example.com to www.example.com).
resource "coolify_application" "stack" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  git_public = {
    repository = "https://github.com/coollabsio/coolify-examples"
    branch     = "main"
    build_pack = "dockercompose"
  }

  base_directory          = "/internal/double-mount"
  docker_compose_location = "/docker-compose.yaml"
  docker_compose_domains = {
    web1 = { domains = ["https://stack.example.com:80"] }
    web2 = {
      domains  = ["https://example.com", "https://www.example.com"]
      redirect = "www"
    }
  }
}

# A private repository that Coolify clones with a deploy key.
variable "deploy_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_private_key" "deploy" {
  name                   = "api-deploy-key"
  private_key_wo         = var.deploy_key
  private_key_wo_version = 1
}

resource "coolify_application" "api" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid
  ports_exposes    = "3000"

  deploy_key = {
    repository       = "git@github.com:owner/api.git"
    branch           = "main"
    build_pack       = "nixpacks"
    private_key_uuid = coolify_private_key.deploy.uuid
  }
}

# A Dockerfile that is not in a repository.
resource "coolify_application" "proxy" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  dockerfile = {
    content = <<-EOT
      FROM caddy:2-alpine
      EXPOSE 80
    EOT
  }
}

# A private repository of a GitHub app that Coolify knows (created in the UI or as coolify_github_app).
data "coolify_github_app" "company" {
  name = "company-github"
}

resource "coolify_application" "shop" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  github_app = {
    github_app_uuid = data.coolify_github_app.company.uuid
    repository      = "owner/shop"
    branch          = "main"
    build_pack      = "nixpacks"
  }
}
