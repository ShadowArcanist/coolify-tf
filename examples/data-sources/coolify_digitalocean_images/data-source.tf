# The slugs of the Ubuntu images.
data "coolify_digitalocean_images" "all" {
  cloud_token_uuid = coolify_cloud_token.digitalocean.uuid
}

output "ubuntu" {
  value = [for i in data.coolify_digitalocean_images.all.images : i.slug if i.distribution == "Ubuntu"]
}
