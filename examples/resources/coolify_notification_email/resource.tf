variable "smtp_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_notification_email" "example" {
  smtp_enabled             = true
  smtp_host                = "smtp.example.com"
  smtp_port                = 587
  smtp_encryption          = "starttls"
  smtp_username            = "coolify"
  smtp_password_wo         = var.smtp_password
  smtp_password_wo_version = 1 # change it to send a new password
  smtp_from_address        = "coolify@example.com"
  smtp_from_name           = "Coolify"
  smtp_recipients          = "ops@example.com"

  deployment_failure_email_notifications = true
  backup_failure_email_notifications     = true
}

# Or send the team's emails with the instance email settings (coolify_setting_email):
# resource "coolify_notification_email" "example" {
#   use_instance_email_settings = true
# }
