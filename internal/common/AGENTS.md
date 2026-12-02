# Common: facts for agents

`internal/common` holds what several packages share: validators, placement, limits, the tags set,
the settings resource and the movers from the community providers.

Also for this package:
- "Tags" in [`internal/tag/AGENTS.md`](../tag/AGENTS.md).

## Settings (notifications, team, instance email)

- One implementation for objects Coolify cannot create or delete: `common.NewSettingsResource`
  (`internal/common/settings.go`), used by `internal/notification` (6 channels), `internal/team`
  and `internal/setting`. Create = PATCH of the configured values (no PATCH when nothing is set:
  Coolify refuses an empty body), Update = PATCH of changed values, Read = GET, **Delete only
  removes the state** (resetting would turn off notifications others rely on). Import IDs are
  fixed: the channel name, `team`, `instance`.
- Routes `GET/PATCH /team`, `/notifications/{email,discord,slack,telegram,pushover,webhook}`,
  `/settings/email` ([routes/api.php#L79-L98](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L79-L98)). PATCH of
  `/settings/email` needs **`write:sensitive`** and a root-team token of an instance admin: those
  tests skip unless `COOLIFY_TEST_WRITE_SENSITIVE=1`.
- Notification PATCH allows the model's `$fillable` and answers 200 with the object
  ([NotificationsController.php#L255-L303](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/NotificationsController.php#L255-L303)); the spec has
  no body fields for it (`TestSettingsFieldsMatchSpec`). Secrets and some plain fields (SMTP host,
  Telegram chat and thread ids) are hidden without `read:sensitive`: kept from state. Webhook URLs
  go through the DNS check of `SafeWebhookUrl`, the team SMTP host through `SafeSmtpHost`.
- No test message is sent, but an enabled channel gets real notifications and Coolify turns a
  channel off after 3 failed deliveries (drift): **acceptance tests never enable a channel**.
- `PATCH /team` accepts **only** `is_build_server_fallback_enabled` and `scan_images_on_new_servers`
  ([TeamController.php#L263-L294](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/TeamController.php#L263-L294)): the team name and description
  are read-only in the API.

## Migration from the community providers

- `common.MoveFrom` (`internal/common/move.go`): each mover copies only the identity of a
  coolify-terraform (`registry.terraform.io/coolify-terraform/coolify`) or SierraJC
  (`registry.terraform.io/sierrajc/coolify`) resource (strings or JSON numbers into String or
  Int64 attributes, `Fixed` values, `When`/`WhenValue` to pick one of our types); the refresh after
  the move reads the rest. Unit tests use `acctest.CheckMoveState`. Guide:
  `docs-src/public/guides/migrate-from-community-providers.md.tmpl` (rendered to `docs/guides/`).
- Terraform refuses a `moved` block whose `from` and `to` are the same address ("Redundant move
  statement"): both providers use the `coolify_` prefix, so the resource name must change.
  Terraform calls `MoveResourceState` for the same type of another provider (it takes the source
  provider from the state). The framework does not configure the resource before `MoveState`: no
  API client there.
- coolify-terraform's `endpoint` has no `/api/v1` (ours and SierraJC's have it).
- Does not move: shared variables with scope `environment` (their value is a name or a uuid),
  storage backup schedules (Coolify cannot read them), `resource_tag` (use `tags`), SierraJC's
  `application_envs`/`service_envs`, and the action-like resources: `removed {}` and import.
  The end-to-end test `TestAccProject_migration` (coolify-terraform 0.1.37 from the Registry)
  runs only with `COOLIFY_TEST_MIGRATION=1`.

End-to-end migration tests: `TestAcc{Project,Application,Postgresql,Service}_migration`
(`acctest.MigrationSteps`, `acctest.LegacyProviderVersion`); the CI job `migration` runs all of
them.
