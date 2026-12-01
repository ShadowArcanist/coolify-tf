# The monthly prices of the KVM VPS plans: their ids are the item_id of a server.
data "coolify_hostinger_catalog" "vps" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
}

output "monthly" {
  value = flatten([for i in data.coolify_hostinger_catalog.vps.items : [for p in i.prices : p.id if p.period == 1 && p.period_unit == "month"]])
}
