# Migration from the community providers (team only)

Users of the community providers switch with `moved {}` blocks: Terraform >= 1.8 moves state
between resource types of different providers when the target resource implements
`resource.ResourceWithMoveState`. Our resource names stay Coolify-native.

- Code: `MoveState` on every resource with a community counterpart (`common.MoveFrom`,
  `internal/common/move.go`). Facts: `internal/common/AGENTS.md` "Migration from the community
  providers".
- User guide: `docs-src/public/guides/migrate-from-community-providers.md.tmpl`.
- Tests: `TestAcc{Project,Application,Postgresql,Service}_migration` (skip unless
  `COOLIFY_TEST_MIGRATION=1`). CI runs them in the `migration` job: a job of its own with no
  secrets and its own throwaway Coolify, because it runs a third-party provider from the Registry.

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

The community provider `coolify-terraform/coolify` (`coolify_<type>` → ours):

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
