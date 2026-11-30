# A second Docker network on a validated server, e.g. to keep the staging apps apart.
resource "coolify_server_destination" "staging" {
  server_uuid = coolify_server.web.uuid
  network     = "staging"
  name        = "web-1 staging"
}
