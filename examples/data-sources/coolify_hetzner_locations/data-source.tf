# The Hetzner locations, e.g. to check a location before Coolify buys a server there.
data "coolify_hetzner_locations" "all" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
}

output "eu_locations" {
  value = [for l in data.coolify_hetzner_locations.all.locations : l.name if l.network_zone == "eu-central"]
}
