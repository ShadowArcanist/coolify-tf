# TODO: what the provider still needs

This folder is the work plan for people and AI agents that work on this provider. It says
what is missing, in which order to add it, and what each part must handle. The rules for
*how* to write code and tests are in [AGENTS.md](../AGENTS.md); read it first.

Facts here are for the Coolify API of **v4.7.10** (see [api/README.md](../api/README.md)).
A fact marked **(verify)** comes from the spec only: read the controller before you rely on
it. The spec is not exact (AGENTS.md, quirk 12): the controller is the truth.

## Status (2026-11-30)

| Area | Status | File |
|---|---|---|
| Provider settings (`endpoint`, `token`, `allow_insecure`) | done | - |
| `coolify_project` | done, CI green against real Coolify | - |
| `coolify_private_key` (with write-only `private_key_wo`) | done, CI green against real Coolify | - |
| `coolify_project_environment` | done (facts in AGENTS.md "Project environments") | - |
| `coolify_server` | done (facts in AGENTS.md "Servers") | - |
| `coolify_server_destination` | done (facts in AGENTS.md "Destinations"; open server points in [02](02-servers-and-destinations.md)) | - |
| Data sources: project, environment, private key, server, destination, application, database, service, S3 storage, GitHub/GitLab/Gitea apps | done | [03-data-sources.md](03-data-sources.md) |
| `coolify_application` | whole API done | [04-applications.md](04-applications.md) |
| Databases (9 types) | whole API done (backups: `coolify_database_backup`) | [05-databases.md](05-databases.md) |
| `coolify_service` | whole API done | [06-services.md](06-services.md) |
| Environment variables (resource and shared) | done | [07-environment-variables.md](07-environment-variables.md) |
| Other resources (tags, S3, git apps, tokens, storages, tasks, settings) | tags done; **next**: S3 storages | [08-other-resources.md](08-other-resources.md) |
| Operations that are not resources (deploy, start, logs) | done: 14 actions | [09-actions-and-out-of-scope.md](09-actions-and-out-of-scope.md) |
| CI test infrastructure for servers and deploys | todo, blocks 02/04/05/06 acceptance | [10-ci-test-infrastructure.md](10-ci-test-infrastructure.md) |
| Migration from the community providers (`moved {}`, guide) | done; open: end-to-end test in CI | [13-migration.md](13-migration.md) |
| Other Coolify versions (older, v4.8, rc) | v4.5 to v4.7 done (CI matrix); v4.8 and rc open | [14-coolify-versions.md](14-coolify-versions.md) |
| First release (GPG, environment, rulesets, Registry) | todo | [11-release.md](11-release.md) |
| Provider and tooling gaps (devkit, emulator, upgrades) | todo | [12-provider-and-tooling.md](12-provider-and-tooling.md) |

The API has 35 objects that can be resources, 16 settings and 52 read-only lookups
(`aube run devkit missing` in the devkit). The provider has 24 resources and 5 data sources.

## Order and why

1. **Project environment** (done): small, no server needed, and every application, database and
   service lives in an environment.
2. **Server and destination** (done): every application, database and service needs a server and a
   destination. Needs SSH in CI ([10](10-ci-test-infrastructure.md)).
3. **Data sources** (done, except GitHub/Gitea apps): users must find existing servers, destinations, projects and keys by
   name. Without them, users copy uuids from the UI.
4. **Application, database, service**: the main value of the provider. Big schemas.
5. **Environment variables**: needed to run real apps; depend on 4.
6. **Other resources**: in order of user value: tags, S3 storages (database backups need
   them), GitHub/GitLab apps, storages, scheduled tasks, backups, notifications.
7. **Release** only when the provider covers the whole API (decided 2026-12-01: it is the
   official provider, and a release takes the team a few days, so it ships complete;
   [11](11-release.md)). Resource names stay Coolify-native (`coolify_postgresql`,
   `coolify_project_environment`, ...), not the names of community providers.

Do not change this order without asking the user.

## How to work on an item

1. Read the item's file here, then the controller at the tag (links in the file).
2. Follow "How to add a resource" in AGENTS.md: client file, resource file, emulator
   endpoints, tests (`TestAcc<Name>_<case>` and `Test<Name>_<case>`), example, `go generate`,
   CHANGELOG, an AGENTS.md quirk section with links.
3. Run the checks of "Before you commit" in AGENTS.md.
4. Push to `main` (no pull requests in this repo). CI runs the acceptance tests against a
   throwaway Coolify of the pinned version. A resource is done only when CI is green.
5. Update this folder: mark the row "done", delete the item's file or move its open points
   into the next file. Keep facts that still matter in AGENTS.md, not here.

## Rules that every new resource must follow

These come from bugs that were found and fixed; do not repeat them.

- **Trim check.** Every string that Coolify returns gets the `common.Trimmed()` validator
  (`internal/common/validators.go`). Coolify trims all input, so a value with whitespace around it fails the
  apply with "Provider produced inconsistent result".
- **Empty string is null.** Map `""` from the API to null and refuse `""` in the config
  (`stringvalidator.LengthAtLeast(1)`).
- **Save the uuid before the read-back** in Create, so a failed GET leaves a tainted resource
  instead of an orphan. Test it with `failReadAfterCreate` in the emulator (`_readBackFails`).
- **Secrets.** Mark every secret `Sensitive`. When Coolify does not return the secret (it
  hides them without `read:sensitive`), keep it from the plan or state, and offer a
  write-only pair `<name>_wo` + `<name>_wo_version` like `coolify_private_key`.
- **Send only allowed fields.** Request types list exactly the fields of the operation
  (`TestRequestsMatchSpec`). Check `$allowedFields` in the controller too: it can allow more
  or fewer fields than the spec.
- **Replace check.** Add `Test<Name>_replace` with `acctest.CheckRequiresReplace(t, schema, <fields>)`.
  Fields that the update endpoint does not accept need `RequiresReplace`.
- **404 means gone** in Read (remove from state) and in Delete (success). Nothing else does.
  Use `client.IsNotFound`: it is true only for Coolify's own "... not found." answer.
- **Plan-time validation.** Copy the controller's rules: `common.NameRules()`,
  `common.DescriptionRules()`, `common.Characters(min, max)`, patterns from `ValidationPatterns`.
