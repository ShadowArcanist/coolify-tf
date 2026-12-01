# The ids of the SSH keys of the Hostinger account, e.g. for public_key_ids.
data "coolify_hostinger_ssh_keys" "all" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
}

output "keys" {
  value = { for k in data.coolify_hostinger_ssh_keys.all.ssh_keys : k.name => k.id }
}
