# The id of Ubuntu 24.04, for os_id.
data "coolify_vultr_operating_systems" "all" {
  cloud_token_uuid = coolify_cloud_token.vultr.uuid
}

output "ubuntu" {
  value = one([for o in data.coolify_vultr_operating_systems.all.operating_systems : o.id if o.name == "Ubuntu 24.04 LTS x64"])
}
