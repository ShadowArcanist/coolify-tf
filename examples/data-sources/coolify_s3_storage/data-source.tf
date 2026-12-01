# A storage added in the Coolify UI; the data source never gives its key or secret.
data "coolify_s3_storage" "backups" {
  name = "backups"
}

output "backups_storage_uuid" {
  value = data.coolify_s3_storage.backups.uuid
}
