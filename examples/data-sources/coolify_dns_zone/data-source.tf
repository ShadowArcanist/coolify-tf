# The Cloudflare token that can access the zone example.com.
data "coolify_dns_zone" "example" {
  name = "example.com"
}

output "dns_token" {
  value = data.coolify_dns_zone.example.integration_token_uuid
}
