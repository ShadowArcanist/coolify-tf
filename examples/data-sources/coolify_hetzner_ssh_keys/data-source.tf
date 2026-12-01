# The ids of the SSH keys of the Hetzner project, e.g. for hetzner_ssh_key_ids.
data "coolify_hetzner_ssh_keys" "all" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
}

output "ops_keys" {
  value = [for k in data.coolify_hetzner_ssh_keys.all.ssh_keys : k.id if startswith(k.name, "ops-")]
}
