# The key names in the application's secret manager source (never the values).
data "coolify_application_secret_manager_keys" "web" {
  application_uuid = coolify_application_secret_manager.web.application_uuid
}

# Fails the plan when the source has no secret DATABASE_URL.
resource "terraform_data" "check" {
  lifecycle {
    precondition {
      condition     = contains(data.coolify_application_secret_manager_keys.web.keys, "DATABASE_URL")
      error_message = "The secret manager source has no DATABASE_URL."
    }
  }
}
