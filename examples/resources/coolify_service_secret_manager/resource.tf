# The service reads its secrets from the Infisical project's prod environment, folder /tools.
resource "coolify_service_secret_manager" "tools" {
  service_uuid           = coolify_service.tools.uuid
  integration_token_uuid = coolify_integration_token.infisical.uuid
  infisical = {
    project_id  = "6f0c2a1e-1b2c-4d5e-8f90-123456789abc"
    environment = "prod"
    secret_path = "/tools"
  }
}
