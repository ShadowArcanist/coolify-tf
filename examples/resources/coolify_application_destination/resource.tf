# Run the application on a second server too. The destination must be on another server than the
# application's primary destination.
resource "coolify_server_destination" "eu" {
  server_uuid = coolify_server.eu.uuid
  network     = "apps"
}

resource "coolify_application_destination" "eu" {
  application_uuid = coolify_application.web.uuid
  destination_uuid = coolify_server_destination.eu.uuid
}
