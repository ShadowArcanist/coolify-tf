# Runs every night at 03:00. An enabled task needs a token with the deploy permission.
resource "coolify_application_scheduled_task" "example" {
  application_uuid = coolify_application.web.uuid
  name             = "Clear cache"
  command          = "php artisan cache:clear"
  frequency        = "0 3 * * *"
  timeout          = 600
}
