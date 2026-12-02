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

# Start one container of a service with its latest image.
action "coolify_start" "wordpress_db" {
  config {
    service_uuid          = coolify_service.wordpress.uuid
    service_database_uuid = coolify_service_database.mariadb.uuid
    pull_latest           = true
  }
}
