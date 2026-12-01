# The id of the Ubuntu 24.04 template, for template_id.
data "coolify_hostinger_templates" "all" {
  cloud_token_uuid = coolify_cloud_token.hostinger.uuid
}

output "ubuntu" {
  value = one([for t in data.coolify_hostinger_templates.all.templates : t.id if t.name == "Ubuntu 24.04 LTS"])
}
