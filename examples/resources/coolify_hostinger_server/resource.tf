# Coolify buys a Hostinger VPS (Hostinger charges the billing period at once) and adds it as a
# server. Coolify cannot cancel a VPS: destroy only removes the server from Coolify; cancel the
# VPS in hPanel.
data "coolify_hostinger_data_centers" "all" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
}

data "coolify_hostinger_templates" "all" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
}

resource "coolify_hostinger_server" "web" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
  private_key_uuid = coolify_private_key.deploy.uuid

  name           = "web-1.example.com" # Hostinger takes it as host name only with a dot
  item_id        = "hostingercom-vps-kvm2-usd-1m"
  data_center_id = one([for d in data.coolify_hostinger_data_centers.all.data_centers : d.id if d.city == "Amsterdam"])
  template_id    = one([for t in data.coolify_hostinger_templates.all.templates : t.id if t.name == "Ubuntu 24.04 LTS"])
}
