# Actions: facts for agents

`internal/actions` holds the provider's Terraform actions (deploy, start, stop, restart, validate,
run now).

## Actions

- `internal/actions` (named `actions`, not `action`: the framework package is `action`), registered
  in `CoolifyProvider.Actions` (Terraform >= 1.14). 14 actions: `coolify_deploy`, `coolify_start`,
  `coolify_stop`, `coolify_restart`, `coolify_validate_server`, `coolify_validate_s3_storage`,
  `coolify_validate_cloud_token`, `coolify_run_database_backup`, `coolify_run_scheduled_task`,
  `coolify_run_docker_cleanup`, `coolify_run_storage_backup`, `coolify_restart_proxy`,
  `coolify_sync_dns_zones`, `coolify_import_secret_manager_keys`. Never: `POST /disable`,
  `/mcp/enable|disable`; clone, rollback, migrate, server transfer and database import stay out.
- terraform-plugin-testing has no `-invoke` step: tests run actions with
  `lifecycle { action_trigger { events = [after_create] } }`. Most actions need `deploy`; their
  acceptance tests skip without `COOLIFY_TEST_DEPLOY=1` and `_noDeploy` tests prove the 403.
- `POST /deploy` ([DeployController.php#L381](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DeployController.php#L381)) takes `uuid`, `tag`,
  `force`; unknown uuids are left out of the answer (404 only when none is found); refusals are
  200 entries without a `deployment_uuid`. `GET /deployments/{uuid}` status: queued,
  in_progress, finished, failed, cancelled-by-user, skipped: `wait` polls it (applications only:
  services and databases start without a deployment).
- Start/stop/restart: `POST /<kind>/{uuid}/start|stop|restart` (`deploy`); services and databases
  answer 400 "… is already running/stopped." (a warning in the action); databases 409 while
  another start runs. There is no "backup now" route: the action PATCHes the backup with
  `backup_now: true`. Server, S3 and cloud token validation need only `write`; S3 and cloud token
  validation answer at once `{valid, message}` (S3 saves `is_usable`).
- CI sets `API_FAILED_REQUEST_RATE_LIMIT=1000`: the refusal tests send many 403s on purpose, and
  Coolify blocks a token after 30 failed requests a minute (1, 5, then 15 minutes).
