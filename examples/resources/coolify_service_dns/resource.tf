# The service has the URL https://tools.example.com for its it-tools container; the Cloudflare
# token can access the zone example.com.
resource "coolify_service_dns" "tools" {
  service_uuid           = coolify_service.tools.uuid
  hostname               = "tools.example.com"
  integration_token_uuid = coolify_integration_token.cloudflare.uuid
  # An old record of tools.example.com at Cloudflare (e.g. of another server) is pointed here.
  replace_existing_record = true
}
