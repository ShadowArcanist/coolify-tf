# Pass the secret in as an ephemeral variable (e.g. TF_VAR_cloudflare_api_token): with token_wo,
# Terraform never stores it in the plan or the state.
variable "cloudflare_api_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

# A Cloudflare API token with Zone -> Zone -> Read and Zone -> DNS -> Edit. Coolify checks it with
# Cloudflare and reads the zones it can access.
resource "coolify_integration_token" "cloudflare" {
  type             = "cloudflare"
  name             = "Cloudflare DNS"
  token_wo         = var.cloudflare_api_token
  token_wo_version = 1 # change it to send a new token
  automatic_dns    = false
}

variable "vault_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

# A HashiCorp Vault server as secret manager.
resource "coolify_integration_token" "vault" {
  type             = "vault"
  name             = "Vault"
  base_url         = "https://vault.example.com"
  namespace        = "team-a"
  token_wo         = var.vault_token
  token_wo_version = 1
}
