# The applications, databases and services on a server.
data "coolify_server_resources" "build" {
  server_uuid = coolify_server.build.uuid
}

output "server_is_empty" {
  value = length(data.coolify_server_resources.build.resources) == 0
}
