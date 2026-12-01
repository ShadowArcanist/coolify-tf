# A database made in the Coolify UI, of any type.
data "coolify_database" "main" {
  name = "main-db"
}

output "main_db_type" {
  value = data.coolify_database.main.type # e.g. "postgresql"
}
