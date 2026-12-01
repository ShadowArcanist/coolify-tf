variable "telegram_bot_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_notification_telegram" "example" {
  telegram_enabled          = true
  telegram_token_wo         = var.telegram_bot_token
  telegram_token_wo_version = 1 # change it to send a new token
  telegram_chat_id          = "-1001234567890"

  deployment_failure_telegram_notifications = true
  # Send deployment failures to a topic of the chat.
  telegram_notifications_deployment_failure_thread_id = "42"
}
