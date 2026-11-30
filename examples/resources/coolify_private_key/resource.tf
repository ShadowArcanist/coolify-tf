# Pass the key in as an ephemeral variable (e.g. TF_VAR_deploy_key): with private_key_wo,
# Terraform never stores it in the plan or the state.
variable "deploy_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_private_key" "example" {
  name        = "deploy-key"
  description = "Managed by Terraform"

  private_key_wo         = var.deploy_key
  private_key_wo_version = 1 # change it to send a new key
}

# Add this line to ~/.ssh/authorized_keys on the server that Coolify connects to.
output "deploy_key_public" {
  value = coolify_private_key.example.public_key
}
