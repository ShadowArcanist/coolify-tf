# 12 Provider and tooling gaps

Smaller items that are not one resource. Fix them when they get in the way, or together
with a related resource.

## Agreed with the user (2026-12-01)

Done: strict 404 (`client.IsNotFound`), 32 MiB answer limit, the version warning
(`client.TestedVersion`), plan-time name and description validators. Open, in this order:

1. **OpenTofu in the emulator matrix.** Needs the `opentofu/setup-opentofu` action (new
   dependency: the user approves the name and version first). Run the tests with
   `TF_ACC_TERRAFORM_PATH` set to `tofu` and `TF_ACC_PROVIDER_HOST=registry.opentofu.org`.
2. **Split `internal/provider` into packages per domain** (projects, servers, applications,
   databases, services, envs, tags, ...) before the remaining resources: full coverage brings
   many more files. Shared helpers and the emulator need a package that every domain imports.
3. **Data sources** for applications, databases and services.
4. **`moved {}` support** (`ResourceWithMoveState`) from the community providers' types, with
   a migration guide. Our names stay Coolify-native.
5. **Terraform actions** for deploy, restart and the like ([09](09-actions-and-out-of-scope.md)),
   not resources.

## Provider

- **Sweepers.** Acceptance tests against a long-lived instance (devkit, local) can leave
  `tfacc-` objects after a failure. Add `resource.AddTestSweepers` per resource and a
  `TestMain` that calls `resource.TestMain`, so `go test ./internal/provider -sweep=all`
  deletes them. Not needed for CI (fresh Coolify per run).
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
  `errorText("...")` (provider_test.go), which allows any whitespace between words.

## Coolify emulator (`internal/provider/coolify_emulator_test.go`)

- Split per area since 2026-11-30 (`coolify_emulator_<area>_test.go`); the shared parts
  (`readInput`, `validationErrors`, routing) are in `coolify_emulator_test.go`. Add a new area
  in its own file.
- It copies Coolify's behavior; cite the controller lines in a comment for every rule.
- It runs requests one at a time, so it cannot show races of the real API (example: two
  parallel creates of the same private key get another message). Acceptance tests catch them.

## Devkit (`~/Developer/coolify/terraform-devkit`)

- **The "missing" list is stale after provider changes.** `aube run devkit missing` reads the
  schema of the last good build: on 2026-11-30 it still listed `coolify_private_key` as
  missing. Run `aube run devkit build` first, or make `missing` rebuild (or warn) when the
  provider repo has commits newer than the build.
- The devkit's contract checks know the test case names `basic, update, replace, import,
  disappears, schema`. New names (`validation`, `readBackFails`, `changedOutside`,
  `writeOnly`) are not shown, and neither are the data source tests
  (`Test(Acc)<Name>DataSource_<case>`); add them if the UI should show them.

## Moving to a new Coolify version

1. `aube run devkit versions` and `aube run devkit spec-diff` show what changed.
2. Update `api/openapi.json` and the table in `api/README.md` (tag, commit, sha).
3. Read the changed controllers; update the emulator, the request types and the AGENTS.md
   quirk links (they point to the tag).
4. CI starts the new version automatically (it reads `api/README.md`).
5. Update the "Coolify API of vX" lines in README.md, CHANGELOG NOTES and this folder.
