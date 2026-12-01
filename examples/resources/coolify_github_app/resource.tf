# The values come from the settings page of the GitHub app at GitHub. Pass the secrets and the
# app's private key in as ephemeral variables: with the _wo attributes, Terraform never stores
# them in the plan or the state.
variable "github_app_private_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

variable "github_app_client_secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

variable "github_app_webhook_secret" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_private_key" "github_app" {
  name                   = "github-app-key"
  private_key_wo         = var.github_app_private_key
  private_key_wo_version = 1
}

resource "coolify_github_app" "example" {
  name            = "my-coolify-app"
  organization    = "my-org"
  html_url        = "https://github.com"
  app_id          = 123456
  installation_id = 7891011
  client_id       = "Iv1.0123456789abcdef"

  client_secret_wo          = var.github_app_client_secret
  client_secret_wo_version  = 1 # change it to send a new secret
  webhook_secret_wo         = var.github_app_webhook_secret
  webhook_secret_wo_version = 1

  private_key_uuid = coolify_private_key.github_app.uuid
}
