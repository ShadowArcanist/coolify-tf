# Check the connection after every create and change of the storage: a wrong key or bucket
# fails the apply.
resource "coolify_s3_storage" "backups" {
  name     = "backups"
  endpoint = "https://s3.eu-central-1.amazonaws.com"
  bucket   = "my-coolify-backups"
  region   = "eu-central-1"
  key      = var.s3_access_key_id

  secret_wo         = var.s3_secret_key
  secret_wo_version = 1

  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.coolify_validate_s3_storage.backups]
    }
  }
}

action "coolify_validate_s3_storage" "backups" {
  config {
    s3_storage_uuid = coolify_s3_storage.backups.uuid
  }
}
