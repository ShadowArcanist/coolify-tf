# Stop a service when you ask for it:
#   terraform apply -invoke=action.coolify_stop.wordpress
action "coolify_stop" "wordpress" {
  config {
    service_uuid   = coolify_service.wordpress.uuid
    docker_cleanup = false # keep unused images and networks
  }
}

# Stop one container of a service; the other containers keep running.
action "coolify_stop" "wordpress_web" {
  config {
    service_uuid             = coolify_service.wordpress.uuid
    service_application_uuid = coolify_service_application.wordpress.uuid
  }
}
