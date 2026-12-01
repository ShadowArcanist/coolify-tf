# Coolify buys a Vultr instance (this costs money) and adds it as a server. The machine fields
# (region, plan, os_id, ...) cannot change: a new value buys a new instance. Destroy deletes the
# instance too, which needs the deploy permission of the API token.
data "coolify_vultr_operating_systems" "all" {
  cloud_token_uuid = coolify_cloud_token.vultr.uuid
}

resource "coolify_vultr_server" "web" {
  cloud_token_uuid = coolify_cloud_token.vultr.uuid
  private_key_uuid = coolify_private_key.deploy.uuid

  name   = "web-1"
  region = "fra"
  plan   = "vc2-1c-1gb"
  os_id  = one([for o in data.coolify_vultr_operating_systems.all.operating_systems : o.id if o.name == "Ubuntu 24.04 LTS x64"])

  # Keep the instance when Terraform destroys the server (no deploy permission needed then).
  delete_from_provider = false
}
