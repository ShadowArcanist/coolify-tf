# A second Docker volume: Coolify names it "<database_uuid>-archive".
resource "coolify_database_storage" "archive" {
  database_uuid = coolify_postgresql.main.uuid
  type          = "persistent"
  name          = "archive"
  mount_path    = "/var/lib/postgresql/archive"
}

# A file of the server, mounted in the container. Coolify never writes or deletes it.
resource "coolify_database_storage" "ca" {
  database_uuid = coolify_postgresql.main.uuid
  type          = "file"
  is_host_file  = true
  fs_path       = "/etc/ssl/certs/ca-certificates.crt"
  mount_path    = "/etc/ssl/certs/ca-certificates.crt"
}
