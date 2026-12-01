# Send requests for unknown hosts to the main website, and get certificates from Let's Encrypt.
resource "coolify_server_proxy" "example" {
  server_uuid                  = coolify_server.example.uuid
  redirect_enabled             = true
  redirect_url                 = "https://www.example.com"
  traefik_certificate_resolver = "letsencrypt"
}
