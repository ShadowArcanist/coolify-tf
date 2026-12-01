# Pass the Hetzner API token in as an ephemeral variable (e.g. TF_VAR_hetzner_token): with
# token_wo, Terraform never stores it in the plan or the state. Coolify checks the token with
# Hetzner's API before it stores it.
variable "hetzner_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_cloud_token" "hetzner" {
  name           = "Hetzner production"
  cloud_provider = "hetzner"

  token_wo         = var.hetzner_token
  token_wo_version = 1 # change it to store a new token (this replaces the cloud token)
}
