variable "axiom_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

# Send the logs of the server's containers to Axiom. Needs a token with the deploy permission.
resource "coolify_server_log_drain" "example" {
  server_uuid                 = coolify_server.example.uuid
  is_logdrain_axiom_enabled   = true
  logdrain_axiom_dataset_name = "coolify"
  logdrain_axiom_domain       = "eu-central-1.aws.edge.axiom.co"

  # Write-only: the API key never goes into the state. Change the version to send a new key.
  logdrain_axiom_api_key_wo         = var.axiom_api_key
  logdrain_axiom_api_key_wo_version = 1
}
