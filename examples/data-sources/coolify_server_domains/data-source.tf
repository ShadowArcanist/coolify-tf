# The domains on the server that Coolify runs on, by the IP address they must point to.
data "coolify_server_domains" "localhost" {
  server_uuid = data.coolify_server.localhost.uuid
}

output "domains_by_ip" {
  value = { for a in data.coolify_server_domains.localhost.addresses : a.ip => distinct(a.domains) }
}
