# The team of the API token. Only the attributes in the configuration are managed.
resource "coolify_team" "this" {
  is_build_server_fallback_enabled = false
  scan_images_on_new_servers       = true
}

output "team_name" {
  value = coolify_team.this.name
}
