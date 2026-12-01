# The application has the domain https://app.example.com; the Cloudflare token can access the
# zone example.com. Coolify points app.example.com to the public address of the server.
resource "coolify_application_dns" "app" {
  application_uuid       = coolify_application.web.uuid
  hostname               = "app.example.com"
  integration_token_uuid = coolify_integration_token.cloudflare.uuid
}

# An AAAA record for the same domain: the public IPv6 address of the server.
resource "coolify_application_dns" "app_ipv6" {
  application_uuid       = coolify_application.web.uuid
  hostname               = "app.example.com"
  integration_token_uuid = coolify_integration_token.cloudflare.uuid
  address                = "2001:db8::10"
}
