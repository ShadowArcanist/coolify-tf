# The id of the private network "private", for hetzner_network_ids.
data "coolify_hetzner_networks" "all" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
}

output "private_network" {
  value = one([for n in data.coolify_hetzner_networks.all.networks : n.id if n.name == "private"])
}
