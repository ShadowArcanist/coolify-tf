# 13 Migration from the community providers

Agreed with the user (2026-12-01): users of the community providers can switch with `moved {}`
blocks (Terraform >= 1.8 moves between resource types of different providers when the target
resource implements `resource.ResourceWithMoveState`). Our names stay Coolify-native. Plus a
migration guide in `docs/guides/` (tfplugindocs renders `docs-src/public/guides/*.md.tmpl`).

**Done (2026-12-01):** `MoveState` on every resource with a community counterpart, the guide
(`docs/guides/migrate-from-community-providers.md`) and the end-to-end test
`TestAccProject_migration` (skips unless `COOLIFY_TEST_MIGRATION=1`). Facts in `internal/common/AGENTS.md`
"Migration from the community providers". CI runs the end-to-end test in the `migration` job
of `.github/workflows/ci.yaml`: a job of its own with no secrets and its own throwaway Coolify,
because it runs a third-party provider (agreed with the user 2026-12-01).

## The community providers (checked 2026-12-01)

| Provider | Registry address | Size |
|---|---|---|
| coolify-terraform | `registry.terraform.io/coolify-terraform/coolify` | ~80 resources, ~94 data sources, active |
| SierraJC | `registry.terraform.io/sierrajc/coolify` | 8 resources, inactive since 2026-01 |

Both store `uuid` (and the parent uuids) in the state, so `MoveState` only has to copy the
identity: our Read fills everything else from the API on the next refresh. Secrets cannot come
from the API: the user's configuration sets them (`*_wo` attributes get no value from a move; the
first plan sends them again when their version is set).

## Type mapping

coolify-terraform (`coolify_<type>` → ours):

| Theirs | Ours | Identity to copy |
|---|---|---|
| `project` | `coolify_project` | uuid |
| `environment` | `coolify_project_environment` | uuid, project_uuid |
| `private_key` | `coolify_private_key` | uuid |
| `server` | `coolify_server` | uuid |
| `destination` | `coolify_server_destination` | uuid, server_uuid |
| `application`, `application_docker_image`, `application_dockerfile`, `application_private_git`, `application_github_app`, `application_gitea_app` | `coolify_application` (source block from the variant) | uuid, project_uuid, environment_uuid (theirs may have environment_name: look it up), server_uuid, destination_uuid |
| `database_<type>` | `coolify_<type>` (postgresql, mysql, mariadb, mongodb, redis, keydb, dragonfly, clickhouse, sqlite) | uuid + placement |
| `service`, `service_application` | `coolify_service`, `coolify_service_application` | uuid + placement / service_uuid + name |
| `environment_variable` | `coolify_application_env` / `coolify_database_env` / `coolify_service_env` (by which parent uuid is set) | uuid, parent uuid |
| `shared_environment_variable` | `coolify_team_env` / `coolify_project_env` / `coolify_project_environment_env` / `coolify_server_env` | id, parent |
| `tag` | `coolify_tag` | uuid |
| `resource_tag` | the `tags` set of the resource (no move: add `tags` to the resource and remove theirs with `removed {}`) | - |
| `s3_storage`, `scheduled_task`, `storage`, `storage_backup`, `database_backup` | `coolify_s3_storage`, `coolify_<kind>_scheduled_task`, `coolify_<kind>_storage`, `coolify_<kind>_storage_backup`, `coolify_database_backup` | uuid + parent |
| `github_app`, `gitlab_app`, `cloud_token`, `cloud_init_script`, `integration_token`, `secret_manager_source` | same names (secret manager: `coolify_<kind>_secret_manager`) | id/uuid (+ parent) |
| `server_hetzner`, `server_digitalocean`, `server_vultr`, `server_hostinger` | `coolify_<cloud>_server` | uuid |
| `server_*` settings, `notification_*`, `instance_email_settings`, `team_settings` | `coolify_server_*`, `coolify_notification_*`, `coolify_setting_email`, `coolify_team` | server uuid / fixed id |
| `server_docker_registry`, `application_destination` | `coolify_server_registry`, `coolify_application_destination` | server uuid + registry / app + destination |
| `*_exec`, `*_validate`, `*_deploy`, `deployment`, `backup_execution`, `resource_action`, `project_config_*`, `envs_bulk`, `api_settings`, `application_archive*`, `application_preview*` | no resource: our actions (`coolify_deploy`, ...) or out of scope; remove with `removed {}` | - |
| `database_influxdb`, `notification_ntfy` | not in Coolify v4.7.10: see "Coolify versions" | - |

SierraJC (`coolify_<type>`): `project`, `server`, `private_key`, `service`, `postgresql_database`
→ `coolify_postgresql`, `mysql_database` → `coolify_mysql`, `application_envs` / `service_envs`
(one resource for many variables) → one `coolify_<kind>_env` per variable (no move: import).

## Work

1. `MoveState` on every mapped resource: one `StateMover` per source (provider address + type),
   reading the source's raw JSON state and copying only the identity attributes; unknown
   sources answer nothing (the framework then tries the next mover).
2. Tests with `terraform-plugin-testing`: a step with the source provider from the Registry
   (`ExternalProviders`) creates the object, the next step uses our provider with a `moved {}`
   block and expects no replace (plan check `ResourceActionUpdate` or `NoOp`).
3. `docs/guides/migrate-from-community-providers.md`: the mapping table, `moved {}` examples,
   what needs `removed {}` or an import, and the secrets the user must set again.

## Coolify versions (next phase)

The coolify-terraform provider supports Coolify 4.1 to 4.8 with checks per version, and has
`database_influxdb` and `notification_ntfy`, which come from Coolify versions after v4.7.10.
Supporting older and newer Coolify versions is the next phase after full coverage: decide with
the user (minimum version, CI matrix, per-version emulator behaviour).
