# Scan the images of the server's resources for vulnerabilities, with 2 GB of memory and
# 2 CPUs for each scanner step.
resource "coolify_server_image_scanning" "example" {
  server_uuid           = coolify_server.example.uuid
  is_image_scan_enabled = true
  image_scan_memory_mb  = 2048
  image_scan_cpus       = 2
}
