# The id of the post-install script "install-tools", for post_install_script_id.
data "coolify_hostinger_post_install_scripts" "all" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
}

output "install_tools" {
  value = one([for s in data.coolify_hostinger_post_install_scripts.all.post_install_scripts : s.id if s.name == "install-tools"])
}
