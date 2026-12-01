# The ids of the SSH keys of the DigitalOcean account, e.g. for digitalocean_ssh_key_ids.
data "coolify_digitalocean_ssh_keys" "all" {
  cloud_token_uuid = coolify_cloud_token.digitalocean.uuid
}

output "keys" {
  value = { for k in data.coolify_digitalocean_ssh_keys.all.ssh_keys : k.name => k.id }
}
