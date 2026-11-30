# 05 `coolify_database` (9 types)

Standalone databases: PostgreSQL, ClickHouse, Dragonfly, Redis, KeyDB, MariaDB, MySQL,
MongoDB, SQLite. Same prerequisites as applications (a `coolify_project_environment`,
[02](02-servers-and-destinations.md), [10](10-ci-test-infrastructure.md)).

## API (v4.7.10), [DatabasesController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php)

| Operation | Route | Controller |
|---|---|---|
| create | `POST /databases/{postgresql,clickhouse,dragonfly,redis,keydb,mariadb,mysql,mongodb,sqlite}` | [#L1601-L2154](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L1601), all call `create_database()` [#L2159](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2159) |
| get | `GET /databases/{uuid}` | [#L522](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L522) |
| update | `PATCH /databases/{uuid}` | [#L650](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L650) |
| delete | `DELETE /databases/{uuid}` | [#L2969](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2969) |
| move | `POST /databases/{uuid}/move` | [#L3449](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L3449) |

Create `$allowedFields` (shared by all types): `name, description, image, public_port,
public_port_timeout, is_public, project_uuid, environment_name, environment_uuid,
server_uuid, destination_uuid, instant_deploy, limits_*` and the type fields
(`postgres_*`, `clickhouse_admin_*`, `dragonfly_password`, `redis_password`, `redis_conf`,
`keydb_*`, `mariadb_*`, `mongo_*`, `mysql_*`, `sqlite_databases`), `tags`. The update
endpoint adds `health_check_*`, `redact_all_env_values_in_logs`,
`include_coolify_default_variables`, `is_log_drain_enabled` (spec `update-database-by-uuid`).

## Behavior to handle

- **`instant_deploy` needs the `deploy` ability** (403), like applications. Default: off.
- **`is_public` without `public_port` is silently set to false** by create. That fails the
  apply with "inconsistent result". Add a validator: `is_public = true` needs `public_port`.
- **Passwords are hidden** unless the token can read secrets (`removeSensitiveData`,
  [#L233](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L233)):
  `postgres_password, redis_password, mysql_password, mysql_root_password, mariadb_*password,
  mongo_initdb_root_password, keydb_password, dragonfly_password, clickhouse_admin_password`,
  plus `internal_db_url`, `external_db_url`, `init_scripts`. Keep them from the plan/state,
  mark them Sensitive, and offer `<name>_wo` pairs. When the user does not set a password,
  Coolify generates one: expose it only if the token can read it, else null (document it).
- **Connection URLs** (`internal_db_url`, `external_db_url`) are useful outputs; they contain
  the password, so they are Sensitive and need `read:sensitive`.
- **Delete is async** like applications, with the same query options. Volumes hold data:
  choose safe defaults with the user.
- The type is create-only: RequiresReplace. So are `project_uuid` and `server_uuid`; use
  `/move` for the environment if it keeps the uuid **(verify)**.

## Decided (2026-11-30)

One resource per type (`coolify_postgresql`, `coolify_redis`, ...), shared code in one helper
file. First version: PostgreSQL and Redis; the other 7 follow the same pattern.

## Done: PostgreSQL and Redis (2026-11-30)

`coolify_postgresql` and `coolify_redis` with placement, name, description, image, is_public,
public_port, limits, the type fields, the password (with a write-only pair) and the
configuration file; 63 acceptance tests green. Facts in AGENTS.md "Databases". Shared code:
`database_common.go`, `shared_attributes.go`; tests: `database_resource_test.go` (one set of
cases for every type).

## Next steps

1. The other 7 types, each a resource with its fields from `update_by_uuid`
   ([#L650](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L650)):
   MySQL, MariaDB, MongoDB (two passwords each: write-only pairs), KeyDB, Dragonfly, ClickHouse,
   SQLite (no public port). Add a `databaseType` to the shared test cases.
2. `health_check_*` (update only: set with a PATCH after the create).
3. `internal_db_url` / `external_db_url` as Sensitive outputs, only for tokens with
   `read:sensitive` (null otherwise; document it).
4. `public_port_timeout`, `custom_docker_run_options` (hidden, keep from state).

## Backups: `coolify_database_backup`

- `POST /databases/{uuid}/backups` ([#L1105](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L1105)),
  `PATCH /databases/{uuid}/backups/{scheduled_backup_uuid}` ([#L1365](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L1365)),
  `DELETE` ([#L3069](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L3069)),
  read via `GET /databases/{uuid}/backups` (list; find by uuid).
- Fields: `frequency` (required, cron or `daily` etc.), `enabled`, `save_s3`,
  `s3_storage_uuid(s)` (needs `coolify_s3_storage`, [08](08-other-resources.md)),
  `databases_to_backup`, `dump_all`, retention fields, `timeout`. `backup_now` is an action,
  not state: leave it out.

## Tests

- PostgreSQL and Redis acceptance tests first (small images); the others in the emulator,
  then add acceptance tests one by one. Creating a database does not need a deploy, so CI
  can test create/update/delete with a reachable server and no `deploy` ability.
