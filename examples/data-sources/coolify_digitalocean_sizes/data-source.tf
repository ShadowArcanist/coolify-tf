# The droplet sizes up to 10 USD per month.
data "coolify_digitalocean_sizes" "all" {
  cloud_token_uuid = coolify_cloud_token.digitalocean.uuid
}

output "small_sizes" {
  value = [for s in data.coolify_digitalocean_sizes.all.sizes : s.slug if s.price_monthly <= 10]
}
