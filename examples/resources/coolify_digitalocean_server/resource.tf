# Coolify buys a DigitalOcean droplet (this costs money) and adds it as a server. The machine
# fields (region, size, image, ...) cannot change: a new value buys a new droplet. Destroy deletes
# the droplet too, which needs the deploy permission of the API token.
resource "coolify_digitalocean_server" "web" {
  cloud_token_uuid = coolify_cloud_token.digitalocean.uuid
  private_key_uuid = coolify_private_key.deploy.uuid

  name   = "web-1"
  region = "fra1"
  size   = "s-1vcpu-1gb"
  image  = "ubuntu-24-04-x64"

  # The script runs as root at the first start (needs deploy). Use cloud_init_script_wo to keep it
  # out of the state.
  cloud_init_script = <<-EOT
    #cloud-config
    package_update: true
    packages:
      - htop
  EOT
}
