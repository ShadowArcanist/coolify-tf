# A cloud token added in the Coolify UI; the data source never gives the token itself.
data "coolify_cloud_token" "hetzner" {
  name = "Hetzner production"
}

output "hetzner_token_uuid" {
  value = data.coolify_cloud_token.hetzner.uuid
}
