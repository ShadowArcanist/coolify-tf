# Pass the key in as a sensitive variable (e.g. TF_VAR_deploy_key) instead of writing it into the configuration.
variable "deploy_key" {
  type      = string
  sensitive = true
}

resource "coolify_private_key" "example" {
  name        = "deploy-key"
  description = "Managed by Terraform"
  private_key = var.deploy_key
}

# Add this line to ~/.ssh/authorized_keys on the server that Coolify connects to.
output "deploy_key_public" {
  value = coolify_private_key.example.public_key
}
