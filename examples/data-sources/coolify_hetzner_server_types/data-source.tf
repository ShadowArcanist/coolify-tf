# The server types that can be ordered in nbg1, with 4 GB of memory or more.
data "coolify_hetzner_server_types" "nbg1" {
  cloud_token_uuid = coolify_cloud_token.hetzner.uuid
  location         = "nbg1"
}

output "types" {
  value = [for t in data.coolify_hetzner_server_types.nbg1.server_types : t.name if t.memory >= 4 && t.architecture == "x86"]
}
