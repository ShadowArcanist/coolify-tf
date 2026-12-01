# Scheduled tasks: facts for agents

`internal/scheduledtask` holds the scheduled task resources of applications and services.

## Scheduled tasks

- `internal/scheduledtask`: one implementation for `coolify_application_scheduled_task` and
  `coolify_service_scheduled_task`. Routes `GET/POST /applications|services/{uuid}/scheduled-tasks`,
  `PATCH/DELETE .../scheduled-tasks/{task_uuid}` (read/write/write/delete,
  [routes/api.php#L480-L492](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L480-L492)).
  No GET of one task: Read lists. `execute` (needs `deploy`) and `executions` are actions and logs.
- Allowed fields: `name, command, frequency, container, timeout, use_shell, enabled`
  ([ScheduledTasksController.php#L81-L91](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ScheduledTasksController.php#L81-L91));
  defaults timeout 300, use_shell and enabled true. Create (201) and update (200) answer the whole
  task, so there is no read-back. Update `fill()`s the sent fields: `container` is always sent, null clears it.
- `frequency` must pass `validate_cron_expression()` (422 "Invalid cron expression or frequency
  format."): Coolify's named frequencies or a 5-field cron that poliander/cron accepts and that
  can occur; `common.Frequency()` ports it (`internal/common/frequency.go`).
- An **enabled** task needs the `deploy` ability (403) on create and on every update while it
  stays enabled ([#L42-L49](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ScheduledTasksController.php#L42-L49)):
  the CI tests use `enabled = false`.
- `command` is hidden without `read:sensitive`
  ([#L19-L32](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ScheduledTasksController.php#L19-L32)):
  kept from the state. The name goes through `strip_tags`: `<` is refused. Coolify disables a task
  after 10 failed runs in a row over 24 hours; the next apply enables it again.
