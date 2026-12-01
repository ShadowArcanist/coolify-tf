# Start a database when you ask for it:
#   terraform apply -invoke=action.coolify_start.db
action "coolify_start" "db" {
  config {
    database_uuid = coolify_postgresql.db.uuid
  }
}

# Start an application (a deployment) and wait until it runs.
action "coolify_start" "web" {
  config {
    application_uuid = coolify_application.web.uuid
    wait             = true
  }
}
