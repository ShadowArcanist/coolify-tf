# Collect metrics with Sentinel and keep them for 14 days; keep client IPs only anonymized.
# Needs a token with the deploy permission.
resource "coolify_server_sentinel" "example" {
  server_uuid                   = coolify_server.example.uuid
  is_metrics_enabled            = true
  sentinel_metrics_history_days = 14
  traffic_ip_mode               = "anonymized"
}
