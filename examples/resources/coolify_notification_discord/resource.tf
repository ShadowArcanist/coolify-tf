# Pass the webhook URL in as an ephemeral variable: with discord_webhook_url_wo, Terraform never
# stores it in the plan or the state.
variable "discord_webhook_url" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_notification_discord" "example" {
  discord_enabled                = true
  discord_webhook_url_wo         = var.discord_webhook_url
  discord_webhook_url_wo_version = 1 # change it to send a new URL
  discord_ping_enabled           = true

  deployment_success_discord_notifications = true
  deployment_failure_discord_notifications = true
  backup_failure_discord_notifications     = true
  server_unreachable_discord_notifications = true
}
