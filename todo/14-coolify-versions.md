# 14 Coolify versions (next phase, decide with the user)

The provider is written and tested for v4.7.10 (`client.TestedVersion`, api/README.md). Configure
warns when Coolify is older. After full coverage the user wants to support older Coolify
versions and to follow new ones (2026-12-01). Facts for the decisions:

## Newer: v4.8.0-rc.1 (in testing, spec diff 2026-12-01)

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

## Older

Specs in the devkit: v4.4.1, v4.4.6, v4.7.10. Between v4.4.6 and v4.7.10 most of today's
resources were added or changed (token abilities like `delete`, environment `uuid`s, many
fields). The community provider `coolify-terraform` claims 4.1 to 4.8 with checks per version.

## Decide with the user

1. **Minimum version.** Options: only the newest minor (4.7.x, then 4.8.x), or a range (4.4 to
   newest) with per-version behaviour (fields and resources that refuse older versions with a
   clear error instead of a 404/422).
2. **How to follow new versions.** A CI matrix of acceptance tests over the supported versions
   (one throwaway Coolify per version, `coolify-up.sh` already takes the version from
   api/README.md), and a scheduled job that diffs the newest release spec.
3. **Release candidates.** Whether rc versions get their own provider builds (e.g. a `-rc`
   provider version tested against the rc), and how features of an rc (ntfy, influxdb) are
   gated until the release.
4. **Per-version code.** The client knows the instance version (`Client.Version`): attributes
   that need a newer Coolify can fail at plan time with "needs Coolify >= X".
