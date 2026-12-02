# 08 Other resources and settings

Smaller objects, in a proposed order (user value first). Each line is one resource unless it
says otherwise. Check every controller before you start: these notes come mostly from the
spec (v4.7.10) and need **(verify)** against the controller.

## Resources

| # | Resource | Routes | Notes |
|---|---|---|---|
| 1 | `coolify_tag` | `POST /tags`, `PATCH/DELETE /tags/{uuid}`, list `GET /tags` | **Done (2026-11-30)**, facts in `internal/tag/AGENTS.md` "Tags". |
| 2 | Tags of applications, databases, services | `POST /<kind>/{uuid}/tags`, `DELETE /<kind>/{uuid}/tags/{tag_uuid}`, list | **Done (2026-11-30)**: a `tags` set on the resources (decided with the user; no attachment resources). |
| 3 | `coolify_s3_storage` **(done 2026-12-01; types s3/sftp/ftps/webdav, facts in `internal/s3storage/AGENTS.md`)** | `GET/POST /s3-storages`, `GET/PATCH/DELETE /s3-storages/{uuid}`, `POST .../validate` | Required `name, endpoint, key`; `secret` is a secret (Sensitive + `secret_wo`). Needed for database backups. `validate` is an action. |
| 4 | `coolify_github_app` **(done 2026-12-01)** | `GET/POST /github-apps`, `PATCH/DELETE /github-apps/{github_app_id}` | The id is an **integer** `github_app_id` (AGENTS.md quirk 8). Required `name, html_url, app_id, installation_id, client_id, client_secret, private_key_uuid`; secrets `client_secret`, `webhook_secret`. No single GET: read from the list. |
| 5 | `coolify_gitlab_app` **(done 2026-12-01)** | `GET/POST /gitlab-apps`, `PATCH/DELETE /gitlab-apps/{gitlab_app_id}` | Integer id. Secrets `client_secret`, `webhook_token`. |
| 6 | `coolify_application_storage`, `coolify_database_storage`, `coolify_service_storage` **(done 2026-12-01)** | `GET/POST/PATCH /<kind>/{uuid}/storages`, `DELETE .../storages/{storage_uuid}` | Volumes and file mounts. Create needs `type, mount_path`; `content` for files. PATCH has no id in the path: check how the controller finds the storage. |
| 7 | Storage backup schedules **(done 2026-12-01)** | `PUT/DELETE /<kind>/{uuid}/storages/{storage_uuid}/backups` | `PUT` = create or replace (idempotent): Create and Update both PUT. Required `frequency`. `run` is an action. |
| 8 | `coolify_application_scheduled_task`, `coolify_service_scheduled_task` **(done 2026-12-01)** | `GET/POST /<kind>/{uuid}/scheduled-tasks`, `PATCH/DELETE .../{task_uuid}` | Required `name, command, frequency`. `execute` and `executions` are actions/logs. |
| 9 | `coolify_database_backup` **(done 2026-12-01; open: `delete_s3` on destroy, data source)** | see [05](05-databases.md) | |
| 10 | `coolify_cloud_token` **(done 2026-12-01)** | `GET/POST /cloud-tokens`, `GET/PATCH/DELETE /cloud-tokens/{uuid}`, `validate` | Required `provider, token, name`; `token` is a secret. Needed for cloud servers. |
| 11 | `coolify_cloud_init_script` **(done 2026-12-01)** | `GET/POST /cloud-init-scripts`, `GET/PATCH/DELETE .../{uuid}` | Required `name, script`. |
| 12 | Cloud servers **(done 2026-12-01, one resource per cloud + catalogs)** | `POST /servers/{hetzner,digitalocean,vultr,hostinger}` | Create variants of `coolify_server` that also buy a machine (costs money). Delete with `delete_from_provider` needs the `deploy` ability. Emulator tests only; never in CI against real clouds. |
| 13 | `coolify_integration_token` **(done 2026-12-01)** | `GET/POST /security/integration-tokens`, `GET/PATCH/DELETE .../{uuid}`, `sync-zones` | DNS / secret manager providers. `token` is a secret. |
| 14 | `coolify_application_dns`, `coolify_service_dns` **(done 2026-12-01)** | `POST /<kind>/{uuid}/dns` (`hostname`, `integration_token_uuid`, `address`), `POST .../dns/replace`, `DELETE .../dns/{hostname}` | Identity is the hostname. Needs an integration token. |
| 15 | `coolify_server_registry` **(done 2026-12-01)** | `GET/POST /servers/{uuid}/registries`, `DELETE .../{registry}` | Docker registry login. `POST` needs `write` **and `deploy`**. `password` is a secret and never readable: write-only pair. |
| 16 | `coolify_application_destination` **(done 2026-12-01)** | `GET/POST /applications/{uuid}/destinations`, `DELETE .../{destination_uuid}` | Extra destinations of an app (multi-server). Attachment: RequiresReplace. |
| 17 | Secret manager source **(done 2026-12-01; `import` is an action for later)** | `GET/PATCH/DELETE /{resource_type}/{uuid}/secret-manager` (+ keys, references, import) | Decide later; overlaps with env vars. |

## Settings (singletons: GET + PATCH, no create or delete)

| Setting | Routes | Notes |
|---|---|---|
| Team notifications: email, discord, slack, telegram, pushover, webhook **(done 2026-12-01)** | `GET/PATCH /notifications/<channel>` | 6 resources, one per channel, e.g. `coolify_notification_discord`. Many secrets (webhook URLs, tokens, SMTP password). The spec has no request body fields for these: read the controller. |
| Instance email **(done 2026-12-01)** | `GET/PATCH /settings/email` | Instance-wide; probably needs a root token **(verify)**. |
| Team **(done 2026-12-01)** | `GET/PATCH /team` | Only `is_build_server_fallback_enabled` and `scan_images_on_new_servers` can change; name and description are read-only. |
| Server settings **(done 2026-12-01, separate resources)** | `/servers/{uuid}/docker-cleanup`, `/log-drains`, `/sentinel`, `/image-scanning`, `/cloudflare-tunnel`, `/proxy` | `log-drains` and `sentinel` PATCH need `deploy`. Could be nested blocks of `coolify_server` or own resources: decide with the user. |

Pattern for a settings resource:

- Create = PATCH with the configured values (the object always exists).
- Read = GET. Import ID = the parent uuid (or a fixed id like `team`).
- Delete = remove from state only, and say so in the docs (Coolify cannot delete a setting).
  Do not reset values on destroy unless the user asks for it.
- Only the attributes in the configuration are managed: Optional + Computed for the rest.

## Not resources

Tags that only list (`Gitea Apps` list, `Teams` list, `Audit Events`, `Vulnerabilities`,
`Deployments` list, logs, executions, rollback images): data sources at most
([03](03-data-sources.md)), most of them never. Actions: [09](09-actions-and-out-of-scope.md).
