# Coolify versions (team only)

The provider supports Coolify v4.5.1 (`client.MinimumVersion`) to v4.7.10 (`client.TestedVersion`,
`api/README.md`) and refuses older versions. It does not check a newer version: no warning. CI runs
the acceptance tests on the newest patch of each minor version: v4.5.3, v4.6.0 and v4.7.10. A
resource or attribute that a later Coolify added fails at plan time with the version it needs
(AGENTS.md "Coolify versions" has the rules and helpers).

## What each version has

The minimum is v4.5.1, because on v4.5.0 an env var update without `value` clears the value (and
sets `is_literal` of an application variable to false); the provider leaves out an unchanged
value. Rules and helpers: AGENTS.md "Coolify versions". Facts from the controllers and
routes/api.php at the three tags (research 2026-12-01):

| Item | Needs |
|---|---|
| `coolify_application.gitea_app`, data source `coolify_gitea_app` | 4.7 |
| `coolify_application.git_https_username`, `git_https_password` (+ `_wo`) | 4.6 |
| `coolify_application.is_auto_cancel_queued_deployments_enabled`, `is_auto_cancel_building_deployments_enabled`, `include_network_hosts_in_build`, `is_image_scan_enabled` | 4.7 |
| `coolify_application.ports_mappings` other than `host:container[,...]` (IP, range, `/proto`) | 4.6 |
| `coolify_deploy.cancel_previous = "queued"` or `"building"` | 4.7 (before: the query is ignored) |
| `delete_backups = true` (application, databases, service) | 4.7 (before: ignored; a destroy always deletes the volume backups, never the database dumps) |
| `coolify_integration_token`, `coolify_<kind>_dns`, `coolify_dns_zone`, `coolify_sync_dns_zones` | 4.6 |
| `coolify_<kind>_secret_manager`, `coolify_<kind>_secret_manager_keys`, `coolify_import_secret_manager_keys` | 4.6 |
| `coolify_server.public_ipv4`, `public_ipv6` | 4.7 |
| `coolify_server.ssh_host_key` | 4.7 (before: 422 "This field is not allowed.") |
| `coolify_server.remove_ssh_key = true` | 4.7 (before: the query is ignored) |
| `coolify_s3_storage.type` other than s3, `skip_tls_verification = true`, `private_key_uuid` | 4.7 |
| `coolify_server_image_scanning` | 4.7; `image_scan_memory_mb` 4.7.2; `image_scan_syft_timeout`, `image_scan_grype_timeout`, `image_scan_cpus` 4.7.3 |
| `coolify_<kind>_scheduled_task.use_shell = false` | 4.7 |
| `coolify_team.scan_images_on_new_servers`, the `image_vulnerabilities_*` notification attributes, the `resend_from_*` / `notification_from_*` email attributes | 4.7 |
| everything else | 4.5 |

Other differences:
- Token abilities: `delete` exists since v4.6.0 (a migration gives it to every `write` token).
  On v4.5 every DELETE needs `write`, and deleting an application, database or service needs
  `deploy`.
- `API_FAILED_REQUEST_RATE_LIMIT` and the failed-request throttle exist only since v4.7.
- Before v4.7 the root user seeder checks the email's mail DNS records (`coolify-up.sh` creates
  the root user itself when the seeder skipped it).
- Before v4.7 a skipped deploy ("already queued") answers a deployment uuid that does not exist.
- The default database images changed in v4.7 (valkey for redis, postgres 18, ...).
- Coolify v4.7 validates more strictly (names, descriptions, health checks, git URLs); the
  provider copies the v4.7 rules, which are safe on older versions.

## Move to a new Coolify version

Work for a Coolify version that is not released yet goes to its version branch (`v4.8.x`), not
to `main` ([releasing.md](releasing.md#branches)). Do these steps on `main` when it is released.

1. Compare the specs: the devkit (`aube run devkit versions`, `aube run devkit spec-diff --from
   v4.7.10 --to <new>`), or a diff of the two `openapi.json` files.
2. Update `api/openapi.json` and the table in `api/README.md` (tag, commit, sha), and set
   `client.TestedVersion` to the new tag (`TestTestedVersionMatchesSpec` keeps them equal).
3. Read the changed controllers; update the emulator, the request types and the controller
   links of the AGENTS.md files (they point to the tag).
4. Update the version that AGENTS.md names (for example "Coolify API quirks (v4.7.10)" and "now
   `v4.7.10`").
5. In the acceptance matrix of `.github/workflows/ci.yaml`, add the new version with its full
   commit (a new patch replaces the line of its minor version), and move the OpenTofu `include`
   row to it. Only the `migration` job reads the tag and commit from `api/README.md`.
6. Update the supported versions in README.md, `docs-src/public`, a change file (`note`) and this
   page.

## Coming: v4.8 (spec diff of v4.8.0-rc.1, 2026-12-01)

`aube run devkit spec-diff --from v4.7.10 --to v4.8.0-rc.1` in the devkit: 36 new operations, 60
changed. What touches the provider:

| Change | Affects |
|---|---|
| `GET /<kind>/{uuid}/storages/{storage_uuid}/backups` (new) | the storage backup schedules can be read: Read, import, drift (today they cannot) |
| Several secret manager sources per resource (`name` on every secret manager route) | `coolify_<kind>_secret_manager` needs a `name` |
| `POST /databases/influxdb`, `influxdb_*` fields | a new `coolify_influxdb` (the database kinds table) |
| `GET/PATCH /notifications/ntfy` | a new `coolify_notification_ntfy` (settings table) |
| `replicas`, `load_balancer_strategy`, `is_sticky_session_enabled`, ... on applications | new application fields |
| `compose_services` on env vars, `copy_value_to_preview` | new env var fields |
| `image_rescan_days`, `unknown_host_status`, sentinel pull/log archive | new server setting fields |
| `project_uuid`/`environment_uuid`/`server_uuid` filters on the lists | data sources can filter |
| Config links and revisions (`/config/links`, environment config plan/export/template) | Coolify's own GitOps: decide whether Terraform should touch it at all |
| Static site archive apps (`/applications/archive*`), exec, metrics, traffic, activities | new source variant (archive upload) / actions / data sources |
| `POST /applications/{uuid}/destinations/{destination_uuid}/deploy` | a deploy action option |

None of the operations the provider uses is removed.
