# The Vultr regions in Europe.
data "coolify_vultr_regions" "all" {
  cloud_token_uuid = coolify_cloud_token.vultr.uuid
}

output "eu_regions" {
  value = [for r in data.coolify_vultr_regions.all.regions : r.id if r.continent == "Europe"]
}
