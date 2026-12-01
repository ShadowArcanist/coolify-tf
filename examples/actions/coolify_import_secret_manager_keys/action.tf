# Create a KEY={{vault.KEY}} variable for every key of the secret manager, once, when you ask for it:
#   terraform apply -invoke=action.coolify_import_secret_manager_keys.web
action "coolify_import_secret_manager_keys" "web" {
  config {
    application_uuid = coolify_application.web.uuid
  }
}
