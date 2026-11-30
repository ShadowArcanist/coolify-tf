variable "database_url" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "coolify_application_env" "example" {
  application_uuid = coolify_application.web.uuid
  key              = "DATABASE_URL"
  value_wo         = var.database_url
  value_wo_version = 1
}
