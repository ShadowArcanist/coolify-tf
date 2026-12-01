# Every application, service and database of the team.
data "coolify_resources" "all" {}

output "stopped_resources" {
  value = [for r in data.coolify_resources.all.resources : r.name if startswith(r.status, "exited")]
}
