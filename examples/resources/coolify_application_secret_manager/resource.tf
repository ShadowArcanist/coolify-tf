# The application reads its secrets from Vault, at secret/apps/web (the token is a
# coolify_integration_token of type "vault").
resource "coolify_application_secret_manager" "web" {
  application_uuid       = coolify_application.web.uuid
  integration_token_uuid = coolify_integration_token.vault.uuid
  vault = {
    mount = "secret"
    path  = "apps/web"
  }
}

# At each deployment Coolify sets DATABASE_URL to the secret DATABASE_URL of the source.
resource "coolify_application_env" "database_url" {
  application_uuid = coolify_application_secret_manager.web.application_uuid
  key              = "DATABASE_URL"
  value            = "{{vault.DATABASE_URL}}"
}
