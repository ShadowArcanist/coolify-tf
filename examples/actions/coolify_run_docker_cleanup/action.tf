# Free disk space on the server now:
#   terraform apply -invoke=action.coolify_run_docker_cleanup.worker
action "coolify_run_docker_cleanup" "worker" {
  config {
    server_uuid            = coolify_server.worker.uuid
    delete_unused_volumes  = false # never delete data
    delete_unused_networks = true
  }
}
