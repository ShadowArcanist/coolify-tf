# Databases: facts for agents

`internal/database` holds the database resources (`coolify_postgresql`, `coolify_redis`, ...) on one
implementation and their data sources.

Also for this package:
- "Data sources of applications, databases, services" in
  [`internal/application/AGENTS.md`](../application/AGENTS.md).

## Databases

- Placement as for applications (destination used only with more than one; 422 for a build-only
  server). Missing environment: 422 "You need to provide a valid environment_name or environment_uuid."
- Shared fields: `name`, `description`, `image`, `is_public`, `public_port` (1024-65535, 400 when
  used by another database), `public_port_timeout`, `limits_*`, `instant_deploy` (needs `deploy`), `tags`.
- PostgreSQL ([#L2297](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2297)):
  `postgres_user`, `postgres_db` (identifier, 1-63), `postgres_password` (1-128; default a random
  64-character password), `postgres_initdb_args`, `postgres_host_auth_method`, `postgres_conf`
  (base64). Defaults: image `postgres:18-alpine`, name `postgresql-database-<uuid>`
  ([databases.php#L31](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/databases.php#L31)).
- Redis ([#L2495](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2495)):
  `redis_password`, `redis_conf` (base64). The password is not a column: Coolify keeps it in the
  env var `REDIS_PASSWORD` (and `REDIS_USERNAME=default`)
  ([databases.php#L52](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/databases.php#L52)).
- Hidden without `read:sensitive`: the passwords, `internal_db_url`, `external_db_url`,
  `init_scripts` and `CONFIGURATION_ATTRIBUTES` (`postgres_conf`/`redis_conf`,
  `custom_docker_run_options`). Keep them from the state; offer `<name>_wo` pairs.
- Update ([#L650](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L650)):
  per-type allowed fields plus `health_check_*` (update only). Changing `is_public` needs the
  `deploy` permission (403): it starts or stops a proxy. Create sets it without `deploy`.
- Create answers `{uuid}` (plus the URLs with `read:sensitive`).
- The resources keep the placement, the passwords and the configuration files from the state;
  `is_public` is sent only when it changes.
- One implementation serves all 9 types (`internal/database`): a `databaseKind` lists the
  readable fields, the secrets (each with a write-only pair) and the configuration file of a type;
  `client.DatabaseTypeFields` lists the request fields, checked against the spec. A new type is a
  new `databaseKinds` entry, a constructor, a `dbType` in the tests and the emulator defaults.
- Per type ([#L2297-L2775](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2297)):
  MySQL and MariaDB have two passwords (root and user); MongoDB's create also takes
  `mongo_initdb_root_password` and `mongo_initdb_database`, which the spec lacks
  (`specMissingFields` in client_test.go); SQLite has no public port and no password, and
  `sqlite_databases` is a comma-separated list of file names. Every password is random (64
  characters) when it is not set ([databases.php](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/databases.php)).

## Databases and services: the whole API (2026-12-01)

- Update-only database fields (`health_check_*`, `redact_all_env_values_in_logs`,
  `include_coolify_default_variables`, `is_log_drain_enabled`) are sent with a PATCH right after
  the create ([DatabasesController.php#L926-L943](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L926)). `redact_*`/`include_*` need
  `manageEnvironment` (team admin); `is_log_drain_enabled = true` answers 422 without a log drain
  on the server. `custom_docker_run_options` cannot be set through the API.
- `internal_db_url`/`external_db_url` and the generated passwords are visible only with
  `read:sensitive` ([#L233-L262](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L233)): Sensitive, null otherwise; with a `_wo` secret the
  state stays null. SQLite has no URLs.
- `POST /databases|services/{uuid}/move` (`environment_uuid` only; any environment of the team)
  replaces the replace for project/environment changes (`common.MovablePlacementAttributes`,
  `common.Move`); the uuid stays.
- Destroy options (`common.DeleteOptionAttributes`) are always sent: `delete_volumes` and
  `delete_backups` default to **false** (Coolify: volumes true), `delete_configurations`,
  `docker_cleanup` true; `delete_connected_networks` (true) only for services and applications
  ([DeleteResourceJob.php#L107](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Jobs/DeleteResourceJob.php#L107)).
- Services: `force_domain_override` is only sent with `urls` (not stored); a domain conflict
  answers 409 with `conflicts[].message` (create rolls back; update keeps the other changes).
  `is_container_label_escape_enabled` and `redact_all_env_values_in_logs` work on create and
  update, `include_coolify_default_variables` on update only ([ServicesController.php#L1260](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1260)).

## Users, names and passwords

Database users and names follow `DB_IDENTIFIER_PATTERN` (`^[A-Za-z_][A-Za-z0-9_]{0,62}$`) and
passwords follow `DB_PASSWORD_PATTERN` (`^[A-Za-z0-9!@#%^*()_+\-=\[\]{}:,.?/~]+$`, 1 to 128
characters), the same at v4.5 to v4.7
([ValidationPatterns.php#L131-L138](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L131)).
The provider checks both at plan time.
