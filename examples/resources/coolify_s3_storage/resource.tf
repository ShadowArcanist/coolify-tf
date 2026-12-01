variable "s3_access_key_id" {
  type = string
}

# Pass the secret key in as an ephemeral variable (e.g. TF_VAR_s3_secret_key): with secret_wo,
# Terraform never stores it in the plan or the state.
variable "s3_secret_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_s3_storage" "backups" {
  name        = "backups"
  description = "Database backups"
  endpoint    = "https://s3.eu-central-1.amazonaws.com"
  bucket      = "my-coolify-backups"
  region      = "eu-central-1"

  key               = var.s3_access_key_id
  secret_wo         = var.s3_secret_key
  secret_wo_version = 1 # change it to send a new secret
}

# An SFTP server (e.g. a storage box) that Coolify logs in to with a private key.
variable "storage_box_ssh_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_private_key" "storage_box" {
  name                   = "storage-box"
  private_key_wo         = var.storage_box_ssh_key
  private_key_wo_version = 1
}

resource "coolify_s3_storage" "storage_box" {
  name             = "storage-box"
  type             = "sftp"
  endpoint         = "sftp://u123456.your-storagebox.de:23/backups"
  key              = "u123456"
  private_key_uuid = coolify_private_key.storage_box.uuid
}
