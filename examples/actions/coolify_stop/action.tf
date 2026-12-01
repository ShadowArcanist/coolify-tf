# Stop a service when you ask for it:
#   terraform apply -invoke=action.coolify_stop.wordpress
action "coolify_stop" "wordpress" {
  config {
    service_uuid   = coolify_service.wordpress.uuid
    docker_cleanup = false # keep unused images and networks
  }
}
