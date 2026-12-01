# Cloud-config YAML; a shell script that starts with #! works too.
resource "coolify_cloud_init_script" "base" {
  name   = "base packages"
  script = <<-EOT
    #cloud-config
    package_update: true
    packages:
      - curl
      - htop
  EOT
}
