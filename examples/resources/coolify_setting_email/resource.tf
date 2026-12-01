# Needs a token of the root team with the write:sensitive (or root) permission.
variable "resend_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_setting_email" "this" {
  smtp_enabled              = false
  resend_enabled            = true
  resend_api_key_wo         = var.resend_api_key
  resend_api_key_wo_version = 1 # change it to send a new key
  resend_from_address       = "coolify@example.com"
  resend_from_name          = "Coolify"
}
