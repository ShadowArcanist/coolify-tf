# The id of the firewall "web", for hetzner_firewall_ids.
data "coolify_hetzner_firewalls" "all" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
}

output "web_firewall" {
  value = one([for f in data.coolify_hetzner_firewalls.all.firewalls : f.id if f.name == "web"])
}
