variable "pushover_api_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_notification_pushover" "example" {
  pushover_enabled              = true
  pushover_user_key             = "your-pushover-user-key"
  pushover_api_token_wo         = var.pushover_api_token
  pushover_api_token_wo_version = 1 # change it to send a new token

  backup_failure_pushover_notifications     = true
  server_unreachable_pushover_notifications = true
}
