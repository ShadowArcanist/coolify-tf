# Validate the server after each change of its connection settings and wait for the result: the
# apply fails with Coolify's validation logs when it cannot log in or Docker is missing. The wait
# needs an API token with read:sensitive: Coolify shows the validation logs only to such a token.
resource "coolify_server" "worker" {
  name             = "worker"
  ip               = "203.0.113.10"
  private_key_uuid = coolify_private_key.worker.uuid
}

# A separate resource triggers the action: an action_trigger in coolify_server.worker, whose action
# refers to that same server, fails with "action reference cycle" when the server changes.
resource "terraform_data" "worker_connection" {
  triggers_replace = [
    coolify_server.worker.ip,
    coolify_server.worker.port,
    coolify_server.worker.user,
    coolify_server.worker.private_key_uuid,
  ]

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.coolify_validate_server.worker]
    }
  }
}

action "coolify_validate_server" "worker" {
  config {
    server_uuid = coolify_server.worker.uuid
    wait        = true
  }
}
