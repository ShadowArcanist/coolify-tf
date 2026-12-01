# A cloud-init script added in the Coolify UI; the data source does not give the script itself.
data "coolify_cloud_init_script" "base" {
  name = "base packages"
}

output "base_script_uuid" {
  value = data.coolify_cloud_init_script.base.uuid
}
