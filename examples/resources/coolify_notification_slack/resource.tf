variable "slack_webhook_url" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_notification_slack" "example" {
  slack_enabled                = true
  slack_webhook_url_wo         = var.slack_webhook_url
  slack_webhook_url_wo_version = 1 # change it to send a new URL

  deployment_failure_slack_notifications = true
  backup_failure_slack_notifications     = true
}
