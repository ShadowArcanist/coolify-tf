# Validate the server again after a change of its connection settings.
resource "coolify_server" "worker" {
  name             = "worker"
  ip               = "203.0.113.10"
  private_key_uuid = coolify_private_key.worker.uuid

  lifecycle {
    action_trigger {
      events  = [after_update]
      actions = [action.coolify_validate_server.worker]
    }
  }
}

action "coolify_validate_server" "worker" {
  config {
    server_uuid = coolify_server.worker.uuid
  }
}
