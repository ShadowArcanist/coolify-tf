# Run the task now:
#   terraform apply -invoke=action.coolify_run_scheduled_task.clear_cache
action "coolify_run_scheduled_task" "clear_cache" {
  config {
    application_uuid = coolify_application.web.uuid
    task_uuid        = coolify_application_scheduled_task.clear_cache.uuid
  }
}
