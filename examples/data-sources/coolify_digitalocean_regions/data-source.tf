# The regions that offer the size s-1vcpu-1gb.
data "coolify_digitalocean_regions" "all" {
  cloud_token_uuid = coolify_cloud_token.digitalocean.uuid
}

output "regions" {
  value = [for r in data.coolify_digitalocean_regions.all.regions : r.slug if contains(r.sizes, "s-1vcpu-1gb")]
}
