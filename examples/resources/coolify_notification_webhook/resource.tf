resource "coolify_notification_webhook" "example" {
  webhook_enabled = true
  webhook_url     = "https://hooks.example.com/coolify"

  deployment_success_webhook_notifications = true
  deployment_failure_webhook_notifications = true
  status_change_webhook_notifications      = true
}
