# The id of Ubuntu 24.04 for x86 servers.
data "coolify_hetzner_images" "all" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
}

output "ubuntu_image" {
  value = one([for i in data.coolify_hetzner_images.all.images : i.id if i.name == "ubuntu-24.04" && i.architecture == "x86"])
}
