# Check that the cloud still accepts the token, when you ask for it:
#   terraform apply -invoke=action.coolify_validate_cloud_token.hetzner
action "coolify_validate_cloud_token" "hetzner" {
  config {
    cloud_token_uuid = coolify_cloud_token.hetzner.uuid
  }
}
