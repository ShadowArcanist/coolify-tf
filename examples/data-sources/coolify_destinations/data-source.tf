# Every destination of the team, e.g. to find the destinations of one Docker network on all servers.
data "coolify_destinations" "all" {}

output "coolify_network_destinations" {
  value = { for d in data.coolify_destinations.all.destinations : d.server_uuid => d.uuid if d.network == "coolify" }
}
