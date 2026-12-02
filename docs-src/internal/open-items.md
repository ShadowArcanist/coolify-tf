# Open items (team only)

What is still open in the provider, with the reason. The whole Coolify v4.7.10 API has a resource,
data source or action; the items here are attributes, options and decisions. Remove an item when it
is done, and keep the facts in the `AGENTS.md` of its package.

## Provider gaps

| Item | Why it is open |
|---|---|
| `coolify_server`: `ssh_host_key` (create only, v4.7: the host key that Coolify trusts at the first connection) and `is_terminal_enabled` (update, every version; not in the spec, so it needs a `client.SpecMissingFields` entry) | Not managed (`internal/server/AGENTS.md`). `is_build_server` is deprecated: `server_role` replaces it. A change of `ssh_host_key` cannot be an update: decide between a replace and the host key reset. |
| `coolify_server` destroy: `remove_ssh_key` (query of the delete, v4.7) | Removes Coolify's public key from `~/.ssh/authorized_keys` on the server before the delete. An opt-in destroy attribute, like the delete options of applications. |
| `coolify_service_application`: `noindex_domains` of `PATCH /services/{uuid}/applications/{app_uuid}` (every version) | Not sent. `url` stays out: `coolify_service.urls` owns it, and two owners would fight. |
| `coolify_deploy`: `cancel_previous` (`none`, `queued`, `building`; v4.7) | Cancels older deployments of the same application before this one. |
| DNS records: `delete_record = false` on destroy (v4.6) | Today a destroy always lets Coolify delete the record at Cloudflare (when Coolify created it and nothing else uses it). |
| `coolify_application`: change an existing application to `dockercompose` | Coolify loads the compose file only on create or deploy. |
| `coolify_database_backup`: `delete_s3` on destroy, and a data source | The destroy keeps the S3 copies (`internal/databasebackup/AGENTS.md`). |
| A server and its destination in one apply | The destination create fails with 400 "Server is not functional." until the server validation ends. Today: the `coolify_validate_server` action with `wait`. A `wait_for_validation` attribute on `coolify_server` would make it one step. |
| Environment variables: the bulk endpoint (`PATCH .../envs/bulk`) as one resource for many variables | Only when users ask: one resource per variable works. |
| More data sources: lists (`coolify_servers`, `coolify_projects`, `coolify_private_keys`), `coolify_version`, `coolify_s3_storage`, `coolify_tags` | Add one only when a resource or a real use case needs it. Name lookups list, filter by exact name and need exactly one match. |
| List resources (Terraform 1.14 `terraform query`) | They let users find and import existing objects in bulk. |
| Configurable timeouts (`terraform-plugin-framework-timeouts`) | For long operations (server validation, deploys with `wait`). A new dependency: agree on the name and version first. |
| Emulator: one helper for the two domain-conflict checks (`application_compose.go`, `serviceURLConflicts` in `services.go`) | They copy two controller paths; share them when one changes. |

## Coolify bugs that we reported

The provider works around each one. Remove the workaround when Coolify fixes the bug.

| Bug | Workaround in the provider |
|---|---|
| [#12752](https://github.com/coollabsio/coolify/issues/12752): a cloud server delete can leave the machine at the cloud, when its cloud token is deleted before the queued `DeleteServer` job runs | A cloud token delete waits `client.CloudDeleteWait` (30 s) after the same run deleted a server of that token. |
| [#12753](https://github.com/coollabsio/coolify/issues/12753): a second persistent storage with the same name gets 500 with an HTML page | On that 500 the provider lists the volumes and names the import ID. |
| [#12754](https://github.com/coollabsio/coolify/issues/12754): create saves a default instead of "0", update saves "0" (private key `description`, server `user`) | The provider refuses "0" for these fields at plan time (`common.NotZero`). |

## Decisions to make

- **Pre-releases for a coming Coolify version.** Proposal: a branch `release/coolify-<x.y>`
  (for example `release/coolify-4.8`) follows the coming version and gets pre-releases
  (`-alpha.N` while that Coolify is unreleased, `-rc.N` while it is a release candidate), with
  the provider's own semver. When that Coolify is released, the branch merges into `main`. Then
  `release.yaml` must also accept a pre-release tag on a `release/*` branch (today: only tags
  on `main`). No automatic builds: the Terraform Registry lists every GitHub release as a
  version.
- **A warning for a new Coolify release.** Nothing tests a new Coolify version before the team
  adds it to the CI matrix. Option: a scheduled job that compares the newest release's spec with
  `api/openapi.json` and opens an issue.
- **Pulumi.** Pulumi can wrap the provider (`pulumi package add terraform-provider`, Pulumi 3.147
  or newer; it reads the OpenTofu Registry by default), but actions do not work there. Nobody has
  tested it with this provider, so the Coolify docs have no Pulumi page. Add one only after a real
  test (`pulumi preview` and `pulumi up` against a Coolify).
