# 12 Provider and tooling gaps

Smaller items that are not one resource. Fix them when they get in the way, or together
with a related resource.

## Agreed with the user (2026-12-01)

Done: strict 404 (`client.IsNotFound`), 32 MiB answer limit, the version warning
(`client.TestedVersion`), plan-time name and description validators. Open, in this order:

1. **OpenTofu in the emulator matrix.** Needs the `opentofu/setup-opentofu` action (new
   dependency: the user approves the name and version first). Run the tests with
   `TF_ACC_TERRAFORM_PATH` set to `tofu` and `TF_ACC_PROVIDER_HOST=registry.opentofu.org`.
2. ~~Split `internal/provider` into packages per domain~~ **done (2026-12-01)**: layout in
   AGENTS.md. New API areas get a new package.
3. **Data sources** for applications, databases and services.
4. **`moved {}` support** (`ResourceWithMoveState`) from the community providers' types, with
   a migration guide. Our names stay Coolify-native.
5. **Terraform actions** for deploy, restart and the like ([09](09-actions-and-out-of-scope.md)),
   not resources.

## Coolify bugs to report to the Coolify team

- **A cloud server delete can leave the machine at the cloud** (found by the CI with fake clouds,
  2026-12-01). The API deletes the server row at once and queues `DeleteServer`, which looks up the
  cloud token only when it runs; when the token is gone by then (Terraform destroys it right
  after the server), the job returns without an error and the machine stays, with its bill
  (`app/Actions/Server/DeleteServer.php`, `deleteFromHetznerById` and the others, v4.5.3 to
  v4.7.10). Without that token it also takes any other token of the team for that cloud. Fix in
  Coolify: pass the token (or its value) to the job when it is queued, or refuse to delete a token
  that a queued server delete needs. The provider works around it: a cloud token delete waits
  `client.CloudDeleteWait` (30 s) after this run deleted a server of that token. Reported:
  https://github.com/coollabsio/coolify/issues/12752 (remove the wait when it is fixed).
- **A second persistent storage with the same name gets 500 with an HTML page** (no check before
  the insert; checked on v4.7.10 2026-12-01): https://github.com/coollabsio/coolify/issues/12753.
  The provider lists the volumes on that 500 and names the import ID.
- **Create saves a default instead of "0", update saves "0"** (private key `description`, server
  `user`; checked on v4.7.10 2026-12-01): https://github.com/coollabsio/coolify/issues/12754. The
  provider refuses "0" for these fields at plan time (`common.NotZero`); allow it when fixed.

## Provider

- Found by the devkit scenarios on the emulator (2026-12-02), confirm on a real Coolify: after an
  import of `coolify_service`, the next plan updates `urls`, `docker_compose` and the container
  lists (an import cannot read the configured compose and urls: document it in the import docs,
  or read what Coolify returns). Env var values are never read back, also with `read:sensitive`
  (by design, so a value changed in the UI shows no drift: say so in the docs).

- `is_raw_compose_deployment_enabled = true` with a build pack other than dockercompose fails
  only at apply (422, ApplicationsController.php#L1713 and #L3842 at v4.7.10): add a plan-time
  check.
- The emulator gives `is_auto_cancel_queued_deployments_enabled` the default false; the spec says
  true: check the migration at v4.7.10 and copy it.

- **Request type checks with controller exceptions.** `TestRequestsMatchSpec` compares
  request types with the spec, but the controllers allow fields that the spec lacks (env vars:
  `is_runtime`, `is_buildtime`, `comment`; servers: `is_terminal_enabled`; applications:
  `custom_nginx_configuration`, ...). Add an explicit, commented exception list in the test
  instead of leaving fields out of the provider.
- **List resources (Terraform 1.14 `terraform query`).** The framework supports list
  resources (`list` package). They let users find and import existing objects in bulk. Useful
  for users who move an existing Coolify setup to Terraform. After the main resources.
- **Ephemeral resources.** A `coolify_private_key` ephemeral resource that generates a key
  without storing it is not needed: users can use `tls_private_key` (ephemeral) with
  `private_key_wo`. Do not add one unless asked.
- **Timeouts.** Long operations (server validation, deploys with `wait`) need configurable
  timeouts (`terraform-plugin-framework-timeouts`, new dependency: tell the user the name
  and version first).
- **Error text.** Terraform wraps long error lines at any space: match API messages with
  `acctest.ErrorText("...")`, which allows any whitespace between words.

## Coolify emulator (`internal/emulator`)

- Two domain-conflict checks copy two controller paths: `application_compose.go`
  (applications) and `serviceURLConflicts` in `services.go`. Share one helper when they change.

- One file per area (`internal/emulator/<area>.go`); the shared parts (`readInput`,
  `validationErrors`, routing) are in `emulator.go`. Add a new area
  in its own file.
- It copies Coolify's behavior; cite the controller lines in a comment for every rule.
- It runs requests one at a time, so it cannot show races of the real API (example: two
  parallel creates of the same private key get another message). Acceptance tests catch them.

## Devkit (`~/Developer/coolify/terraform-devkit`)

**Next (agreed with the user 2026-12-01, do on 2026-12-02):**

1. **The devkit page says that a lot is missing** (the user's screenshot of 2026-12-01 20:26; ask
   the user for it). `aube run devkit missing` on the command line says v4.7.10: 34 of 35
   resources (only `coolify_application_preview`, left out on purpose), 16 of 16 settings, 34 of
   52 data sources. Probable cause: since 2026-12-01 `spec/versions.json` has `current` =
   v4.8.0-rc.1 (the pull script sets the newest spec as current), so the page compares the provider
   with the rc. Check with the user, then: compare with the provider's target (`api/README.md`,
   v4.7.10) by default and show the rc as a separate "coming version" list; check that the
   mapping knows the per-domain packages (`internal/<pkg>`), the actions and the data source
   names; and list the 18 data sources that are not in the provider (logs, executions,
   deployments, ...) with the decision for each (left out on purpose, or to add).
2. **Scenarios.** The devkit runs scenarios (`scenarios/<name>/main.tf` + `scenario.json`, real
   Terraform on the active instance), but has only `project-basic` and `project-minimal`. Add
   scenarios that a real user would write, each with checks: an application with a domain,
   environment variables, a storage, a scheduled task and a deploy action; databases with S3
   backups; a service from a compose file; a second server with settings and destinations; team,
   notifications and instance email; a cloud token with catalog lookups; migration from the
   community provider (`moved {}`); import of existing objects; drift (a change in the Coolify UI,
   then plan). Every name starts with `tfacc-`, and each scenario cleans up after itself. The
   user's test VM (ask the user for its URL and a token) or a throwaway Coolify runs them.

- **The "missing" list is stale after provider changes.** `aube run devkit missing` reads the
  schema of the last good build: on 2026-11-30 it still listed `coolify_private_key` as
  missing. Run `aube run devkit build` first, or make `missing` rebuild (or warn) when the
  provider repo has commits newer than the build.
- The devkit maps `writeOnly`, `changedOutside` and `readBackFails` to contract checks
  (2026-12-01); `validation`, `noDeploy` and other cases prove none. Its cleanup also finds
  `tfacc-` tags, S3 storages, cloud tokens, cloud-init scripts, integration tokens, GitHub/GitLab
  apps (integer ids) and `TFACC_` team variables, so the Go sweepers are not needed.

## Moving to a new Coolify version

1. `aube run devkit versions` and `aube run devkit spec-diff` show what changed.
2. Update `api/openapi.json` and the table in `api/README.md` (tag, commit, sha).
3. Read the changed controllers; update the emulator, the request types and the quirk
   links of the AGENTS.md files (they point to the tag).
4. CI starts the new version automatically (it reads `api/README.md`).
5. Update the "Coolify API of vX" lines in README.md, CHANGELOG NOTES and this folder.
