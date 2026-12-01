# The ids of the SSH keys of the Vultr account, e.g. for vultr_ssh_key_ids.
data "coolify_vultr_ssh_keys" "all" {
  cloud_token_uuid = coolify_cloud_token.vultr.uuid
}

output "keys" {
  value = { for k in data.coolify_vultr_ssh_keys.all.ssh_keys : k.name => k.id }
}
