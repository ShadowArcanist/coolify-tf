# Clean up Docker on the server every night at 03:00 when the disk is 80 % full, also unused
# networks. Destroying the resource keeps these settings in Coolify.
resource "coolify_server_docker_cleanup" "example" {
  server_uuid              = coolify_server.example.uuid
  docker_cleanup_frequency = "0 3 * * *"
  docker_cleanup_threshold = 80
  delete_unused_networks   = true
}
