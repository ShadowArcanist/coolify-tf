# Read the zones of the Cloudflare token again after you gave it access to a new zone:
#   terraform apply -invoke=action.coolify_sync_dns_zones.cloudflare
action "coolify_sync_dns_zones" "cloudflare" {
  config {
    integration_token_uuid = coolify_integration_token.cloudflare.uuid
  }
}
