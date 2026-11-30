variable "server_ssh_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

# The key that Coolify uses for SSH. Its public_key must be in ~/.ssh/authorized_keys of the
# user on the server.
resource "coolify_private_key" "server" {
  name                   = "web-1"
  private_key_wo         = var.server_ssh_key
  private_key_wo_version = 1
}

resource "coolify_server" "web" {
  name             = "web-1"
  description      = "Managed by Terraform"
  ip               = "203.0.113.10"
  private_key_uuid = coolify_private_key.server.uuid

  # Coolify connects over SSH and checks Docker in the background after the apply.
  instant_validate = true
}
