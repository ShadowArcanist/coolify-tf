# A Docker volume: Coolify names it "<application_uuid>-uploads".
resource "coolify_application_storage" "uploads" {
  application_uuid = coolify_application.web.uuid
  type             = "persistent"
  name             = "uploads"
  mount_path       = "/app/uploads"
}

# A directory in the application's directory on the server (/data/coolify/applications/<uuid>/cache).
resource "coolify_application_storage" "cache" {
  application_uuid = coolify_application.web.uuid
  type             = "file"
  is_directory     = true
  fs_path          = "cache"
  mount_path       = "/app/cache"
}

# A file that Coolify writes (needs a token with the deploy permission).
resource "coolify_application_storage" "nginx" {
  application_uuid = coolify_application.web.uuid
  type             = "file"
  mount_path       = "/etc/nginx/conf.d/default.conf"
  content          = <<-EOT
    server {
      listen 80;
      root /usr/share/nginx/html;
    }
  EOT
}
