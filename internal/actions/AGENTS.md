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
- `cancel_previous` of `POST /deploy` (from v4.7.0; v4.5 and v4.6 ignore the query): `none`
  (default), `queued`, `building`; Coolify trims it and takes any case, other values (also an
  empty one) get 400 "cancel_previous must be one of: none, queued, building."
  ([DeployController.php#L395-L398](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DeployController.php#L395)).
  The check comes first, before the uuid/tag checks. Only applications use it, by uuid and by
  tag (#L467, #L513, then #L567); services and databases ignore it.
  `cancel_superseded_deployments` ([applications.php#L191](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/applications.php#L191))
  sets `cancelled-by-user` on the older webhook, API and MCP deployments of the same application,
  pull request and server: `queued` the queued ones, `building` also the in_progress ones without
  `deploy_started_at`; never restart or rollback deployments. It runs after the "Deployment
  already queued for this commit." check (applications.php#L66-L80, the commit of an API deploy is
  the application's `git_commit_sha` or HEAD): without `force`, a second API deploy of the
  same commit is skipped and cancels nothing. The provider takes only the lower case values
  (OneOf), sends nothing when unset, and gates `queued`/`building` at 4.7.0 in ModifyPlan and
  again in Invoke (a value unknown at plan time). The emulator records the mode in the operation
  ("deploy applications/<uuid> cancel_previous=building") and cancels nothing.
- Start/stop/restart: `POST /<kind>/{uuid}/start|stop|restart` (`deploy`); services and databases
  answer 400 "… is already running/stopped." (a warning in the action); databases 409 while
  another start runs. There is no "backup now" route: the action PATCHes the backup with
  `backup_now: true`. Server, S3 and cloud token validation need only `write`; S3 and cloud token
  validation answer at once `{valid, message}` (S3 saves `is_usable`).
- One container of a service: `service_uuid` plus `service_application_uuid` or
  `service_database_uuid` (`AlsoRequires`/`ConflictsWith`) send
  `POST /services/{uuid}/<applications|databases>/{container_uuid}/start|stop|restart`
  ([routes/api.php#L465](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L465),
  #L476, `deploy`; the same routes and controllers from v4.5.1, no version gate). Only start reads
  options: `force` (`compose up --build`) and `latest` (`pull_latest`); stop has no
  `docker_cleanup`, restart no `latest` (ValidateConfig refuses them). The answer is only
  `{message}` ("Service application deploy request queued."), no deployment and no "already
  running"; 400 "Server is not functional." on an unusable server. Jobs:
  `DeployServiceApplication` (`docker compose up -d --no-deps <name>`), `RestartServiceApplication`
  (`docker restart`), `StopServiceApplication` (`docker stop`, then `status = exited`).
  `TestAccResourceOperation_serviceContainers` proves it with the container `status` of the API:
  `exited` after a stop, `running:*` from the server's status check (up to a minute) after a start.
- CI sets `API_FAILED_REQUEST_RATE_LIMIT=1000`: the refusal tests send many 403s on purpose, and
  Coolify blocks a token after 30 failed requests a minute (1, 5, then 15 minutes).
- `coolify_validate_server` with `wait`: reads the server before the POST, then polls GET until
  the server is reachable and usable with no `validation_logs` (success), or new
  `validation_logs` show (an error with the logs as plain text), or `timeout` (default 300 s). A
  server that was reachable and usable before gives no sign when the new validation works: the
  action waits at most a minute (`validationGrace`) for a failure and then ends.
  `TestAccValidateServer_wait` rotates the key of a second server at the SSH test host to one the
  host does not know ("Permission denied") and back, and moves it to port 1.
- Shared variables: an application gets one only where its value names the scope
  (`{{team.KEY}}`, `{{project.KEY}}`, `{{environment.KEY}}`, `{{server.KEY}}`); the same key in
  every scope is fine, and a name that the named scope lacks stays literal (no fallback to another
  scope; [EnvironmentVariable.php#L845-L890](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/EnvironmentVariable.php#L845)).
  `TestAccProof_sharedVariables` (port 18481) deploys this.

## Server validation and SSH connection sharing

Coolify keeps its SSH connection to a server open for a while and reuses it. So a validation right
after a key rotation to a key that the server does not know still works; the new key is used when
that connection closes; the same for a change of the port (seen in CI 2026-12-02: a validation
after the move to port 1 still worked). `TestAccValidateServer_wait` proves the wrong-key failure
only on the emulator, and the "not reachable" failure with a new server at a documentation
address, which Coolify never reached.

## Import secret manager keys

`POST /{applications|services|databases}/{uuid}/secret-manager/import`
([routes/api.php#L282](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L282),
`write`) runs `SecretManagerLink::importMissingReferences`
([SecretManagerLink.php#L93](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/SecretManagerLink.php#L93));
the answer is `{imported, skipped}` with the keys sorted. Keys that do not match
`ENVIRONMENT_VARIABLE_KEY_PATTERN` are skipped on every run. An application also gets a preview
copy of each imported variable. The same at v4.6.0. `TestAccImportSecretManagerKeys_basic` runs in
the group `apps` against OpenBao and writes its own secret through
`COOLIFY_TEST_SECRET_MANAGER_API_URL`.
