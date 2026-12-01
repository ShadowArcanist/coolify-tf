# A GitHub personal access token with read:packages, passed in as an ephemeral variable (e.g.
# TF_VAR_ghcr_token): with password_wo, Terraform never stores it in the plan or the state.
variable "ghcr_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_server_registry" "ghcr" {
  server_uuid = coolify_server.example.uuid
  registry    = "ghcr.io"
  username    = "octocat"

  password_wo         = var.ghcr_token
  password_wo_version = 1 # change it to log in with a new token
}
