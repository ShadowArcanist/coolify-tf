# The id of the data center in Amsterdam, for data_center_id.
data "coolify_hostinger_data_centers" "all" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
}

output "amsterdam" {
  value = one([for d in data.coolify_hostinger_data_centers.all.data_centers : d.id if d.city == "Amsterdam"])
}
