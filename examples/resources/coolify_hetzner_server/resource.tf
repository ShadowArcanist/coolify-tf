# Coolify buys a Hetzner Cloud server (this costs money) and adds it as a server. The machine
# fields (location, server_type, image, ...) cannot change: a new value buys a new machine.
# Destroy deletes the machine at Hetzner too, which needs the deploy permission of the API token.
data "coolify_hetzner_images" "all" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
}

resource "coolify_hetzner_server" "web" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
  private_key_uuid = coolify_private_key.deploy.uuid

  name        = "web-1"
  description = "Web server"
  location    = "nbg1"
  server_type = "cx23"
  image       = one([for i in data.coolify_hetzner_images.all.images : i.id if i.name == "ubuntu-24.04" && i.architecture == "x86"])

  enable_ipv6         = false
  hetzner_network_ids = [3001]
  instant_validate    = true # install Docker and the proxy when the machine is up (needs deploy)
}

output "web_ip" {
  value = coolify_hetzner_server.web.ip
}
