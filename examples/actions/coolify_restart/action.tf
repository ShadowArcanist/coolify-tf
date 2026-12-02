# Restart the service with the latest images when you ask for it:
#   terraform apply -invoke=action.coolify_restart.wordpress
action "coolify_restart" "wordpress" {
  config {
    service_uuid = coolify_service.wordpress.uuid
    pull_latest  = true
  }
}

# Restart an application (without a new build) and wait until it runs again.
action "coolify_restart" "web" {
  config {
    application_uuid = coolify_application.web.uuid
    wait             = true
  }
}

# Restart one container of a service.
action "coolify_restart" "wordpress_web" {
  config {
    service_uuid             = coolify_service.wordpress.uuid
    service_application_uuid = coolify_service_application.wordpress.uuid
  }
}
