# The default destination (network "coolify") of the server that Coolify runs on.
data "coolify_server_destination" "default" {
  server_uuid = data.coolify_server.localhost.uuid
  network     = "coolify"
}
