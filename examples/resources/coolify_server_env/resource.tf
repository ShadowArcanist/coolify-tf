resource "coolify_server_env" "example" {
  server_uuid = data.coolify_server.localhost.uuid
  key         = "REGION"
  value       = "eu-central"
}
