# 07 Environment variables

**Done (2026-11-30):** all 7 resources (resource and shared variables). Facts in `internal/env/AGENTS.md`
"Environment variables". Open: the bulk endpoint (`PATCH .../envs/bulk`) as a map resource if
users ask for it, and a sweeper for leftover `TFACC_*` team variables after failed local runs.

Two families:

- **Resource variables** on an application, a database or a service:
  `coolify_application_env`, `coolify_database_env`, `coolify_service_env`.
- **Shared variables** on a team, a project, an environment or a server, which resources
  reference as `{{team.KEY}}`, `{{project.KEY}}`, ...: `coolify_team_env`,
  `coolify_project_env`, `coolify_project_environment_env`, `coolify_server_env`.

Values are secrets in most configurations: every `value` is `Sensitive` and gets a write-only
pair `value_wo` + `value_wo_version` (same pattern as `coolify_private_key`).

## Resource variables (application shown; databases and services are the same)

| Operation | Route | Controller |
|---|---|---|
| list | `GET /applications/{uuid}/envs` | [ApplicationsController.php#L4204](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4204) |
| create | `POST /applications/{uuid}/envs` | [#L4659](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4659) |
| update | `PATCH /applications/{uuid}/envs` (finds the variable **by key**) | [#L4309](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4309) |
| bulk update | `PATCH /applications/{uuid}/envs/bulk` | [#L4471](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4471) |
| delete | `DELETE /applications/{uuid}/envs/{env_uuid}` | [#L4838](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4838) |

Databases: [DatabasesController.php#L3889-L4382](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L3889).
Services: [ServicesController.php#L1457-L1962](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1457).

### Behavior to handle

- `$allowedFields`: `key, value, is_preview, is_literal, is_multiline, is_shown_once,
  is_runtime, is_buildtime, comment`. The spec lists only the first six: the controller wins
  (add the rest to the request types and to `TestRequestsMatchSpec`'s known exceptions, or
  fix the spec copy note in `internal/env/AGENTS.md`).
- **There is no GET by uuid.** Read lists all variables and finds the one with the stored
  `uuid`. Missing from the list means deleted (remove from state).
- **The key is the identity for update**: PATCH finds the variable by `key` (+ `is_preview`),
  so a key change cannot be an update. `key` and `is_preview` need RequiresReplace.
- **The key is normalized**: trimmed, spaces become `_`
  (`ValidationPatterns::normalizeEnvironmentVariableKey`). Refuse keys that would change
  (validator), or apply would fail with "inconsistent result".
- **Create on an existing key**: 409 "Environment variable already exists. Use PATCH request
  to update it." Show it; do not update silently (that would take over a variable that
  Terraform does not own). Users import it instead.
- **Value visibility**: `removeSensitiveData` hides values without `read:sensitive`
  **(verify the exact fields for resource variables)**. With `is_shown_once = true` the
  value is never returned again, and the lock is permanent: `false` does not unlock it. Keep
  the value from the plan/state; set `is_shown_once` RequiresReplace or document the lock.
- Preview variables (`is_preview = true`) are separate rows with the same key.
- Changing a variable does not restart or redeploy the resource (see [09](09-actions-and-out-of-scope.md)).

### Decided (2026-11-30)

One resource per variable, for resource variables (`coolify_application_env`,
`coolify_database_env`, `coolify_service_env`) and shared variables (`coolify_team_env`,
`coolify_project_env`, `coolify_project_environment_env`, `coolify_server_env`), on one shared
implementation like the databases.

### Verified at v4.7.10

- Key: trimmed, `^[A-Za-z_][A-Za-z0-9_.]*$`, max 255 (`ValidationPatterns::environmentVariableKeyRules`).
- Application: `key, value, is_preview, is_literal, is_multiline, is_shown_once, is_runtime,
  is_buildtime, comment` ([#L4661](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4661));
  defaults: runtime and buildtime true, the others false. Create answers `{uuid}`; 409 when the
  key exists (per preview/non-preview). Update finds the variable by `key` + `is_preview`
  ([#L4311](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4311)),
  sets `value` only when sent; 404 "Environment variable not found.".
- Database and service: `key, value, is_literal, is_multiline, is_shown_once, comment` (no
  preview, runtime or buildtime); no allowed-fields check. The spec lacks `comment` there and
  `is_runtime`, `is_buildtime`, `comment` for applications (`specMissingFields`).
- List (`GET .../envs`) returns uuid, key, the flags and comment; `value` and `real_value` only
  with `read:sensitive`, never when `is_shown_once`.
- Shared ([SharedEnvironmentVariablesController.php#L167-L300](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SharedEnvironmentVariablesController.php#L167)):
  integer `id` (create answers `{id}`), the key can change on update (409 when it exists), no GET
  of one variable: read from the list.

## Shared variables

[SharedEnvironmentVariablesController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SharedEnvironmentVariablesController.php),
routes [routes/api.php#L99-L117](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L99-L117) and
[#L172-L175](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L172-L175).

| Scope | Routes |
|---|---|
| team | `GET/POST /team/envs`, `PATCH/DELETE /team/envs/{env_id}` |
| project | `GET/POST /projects/{uuid}/envs`, `PATCH/DELETE /projects/{uuid}/envs/{env_id}` |
| environment | `GET/POST /projects/{uuid}/environments/{env}/envs`, `PATCH/DELETE .../envs/{env_id}` |
| server | `GET/POST /servers/{uuid}/envs`, `PATCH/DELETE /servers/{uuid}/envs/{env_id}` |

- The id is an **integer** `env_id`, not a uuid. Store it as a string `id` or an Int64.
- Allowed fields: `key, value, is_literal, is_multiline, is_shown_once, comment`.
- 409 on create with an existing key; update can change the key (409 when the new key exists).
- `value` is visible only with `read:sensitive`, and never when `is_shown_once` is true.
- Deleting an environment deletes its shared variables (Environment model hook): CheckDestroy
  must accept that.

## Tests

- Per variable: `_basic`, `_update` (value, flags, comment), `_replace` (key, is_preview),
  `_import` (`<parent_uuid>/<env_uuid>`; ImportStateVerifyIgnore the value), `_disappears`,
  `_validation` (key with spaces, 409 duplicate), `_writeOnly`.
- Acceptance tests for resource variables need an application (Docker image variant, no
  deploy). Shared variables need only a project/environment/server.
