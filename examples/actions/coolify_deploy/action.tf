# Deploy the application after every create and change, and wait until the deployment has
# finished. Needs an API token with the deploy permission.
resource "coolify_application" "web" {
  project_uuid     = coolify_project.example.uuid
  environment_uuid = data.coolify_project_environment.production.uuid
  server_uuid      = data.coolify_server.localhost.uuid

  docker_image = {
    image = "nginx"
    tag   = "1.27-alpine"
  }

  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.coolify_deploy.web]
    }
  }
}

action "coolify_deploy" "web" {
  config {
    uuids   = [coolify_application.web.uuid]
    wait    = true
    timeout = 900 # seconds
  }
}

# Deploy every application and service with the tag "production", when you ask for it:
#   terraform apply -invoke=action.coolify_deploy.production
action "coolify_deploy" "production" {
  config {
    tags  = ["production"]
    force = true # build without the Docker build cache
  }
}
