# Restart the proxy after every change of its settings.
resource "coolify_server_proxy" "worker" {
  server_uuid  = coolify_server.worker.uuid
  redirect_url = "https://example.com"

  lifecycle {
    action_trigger {
      events  = [after_update]
      actions = [action.coolify_restart_proxy.worker]
    }
  }
}

action "coolify_restart_proxy" "worker" {
  config {
    server_uuid = coolify_server.worker.uuid
  }
}
