# The plans of the region fra with 2 GB of memory or more.
data "coolify_vultr_plans" "all" {
  cloud_token_uuid = coolify_cloud_token.vultr.uuid
}

output "plans" {
  value = [for p in data.coolify_vultr_plans.all.plans : p.id if contains(p.locations, "fra") && p.ram >= 2048]
}
