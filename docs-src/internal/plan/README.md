# TODO: what the provider still needs

This folder is the work plan for people and AI agents that work on this provider. It says
what is missing, in which order to add it, and what each part must handle. The rules for
*how* to write code and tests are in [AGENTS.md](../AGENTS.md); read it first.

Facts here are for the Coolify API of **v4.7.10** (see [api/README.md](../api/README.md)); the
provider supports v4.5.1 to v4.7.10 (AGENTS.md "Coolify versions"). A fact marked **(verify)**
comes from the spec only: read the controller before you rely on it. The spec is not exact: the
controller is the truth.

This file holds no counts of resources or tests: they go stale. What the provider registers is
in `internal/provider/provider.go`; what no acceptance test reaches is
`internal/provider/testdata/not-covered.txt` (kept true by `TestCoverage`).

## Status (2026-12-01)

The whole Coolify v4.7.10 API is covered (resources, settings, data sources, actions). Preview
deployments are left out on purpose. Next: the release candidate.

| Area | Status | File |
|---|---|---|
| Resources, settings, data sources, actions of the v4.7.10 API | done | [02](02-servers-and-destinations.md) to [09](09-actions-and-out-of-scope.md) (open points only) |
| CI against real Coolify (servers, deploys, every permission, proofs) | done | [10-ci-test-infrastructure.md](10-ci-test-infrastructure.md) (record) |
| Migration from the community providers (`moved {}`, guide) | done (end-to-end test in CI) | [13-migration.md](13-migration.md) |
| Coolify versions | v4.5 to v4.7 done (CI matrix, plan-time checks); v4.8 and rc builds open | [14-coolify-versions.md](14-coolify-versions.md) |
| Stronger tests (races, outside changes, `not-covered.txt` gaps) | in progress | `not-covered.txt` |
| Production ready, then the move to coollabsio (which publishes it: Registry, GPG, rulesets) | next | [11-release.md](11-release.md) |
| Provider and tooling gaps (devkit "missing" page, devkit scenarios: next, see 12) | open | [12-provider-and-tooling.md](12-provider-and-tooling.md) |

## Order and why

1. **Production ready** (decided 2026-12-01): no new features; deeper tests (races, outside
   changes, every area against real Coolify, the services that tests now skip), the gaps of
   `not-covered.txt` (secrets first), and the random and fuzz tests. Nothing is published
   before the move ([11](11-release.md)).
2. **Move to the coollabsio organization**: the team reviews the AGENTS.md files and
   `not-covered.txt` instead of the whole diff, then publishes.
3. **Coolify v4.8** on a `release/coolify-4.8` branch with pre-releases
   ([11](11-release.md), [14](14-coolify-versions.md)).

Resource names stay Coolify-native (`coolify_postgresql`, `coolify_project_environment`, ...),
not the names of community providers. Do not change this order without asking the user.

## How to work on an item

1. Read the item's file here, then the controller at the tag (links in the file).
2. Follow "How to add a resource" in AGENTS.md: client file, resource file, emulator
   endpoints, tests (`TestAcc<Name>_<case>` and `Test<Name>_<case>`), example, `go generate`,
   a change file (`scripts/change.sh`), a section with links in `internal/<package>/AGENTS.md`.
3. Run the checks of "Before you commit" in AGENTS.md.
4. Push to `main` (no pull requests in this repo). CI runs the acceptance tests against a
   throwaway Coolify of the pinned version. A resource is done only when CI is green.
5. Update this folder: mark the row "done", delete the item's file or move its open points
   into the next file. Keep facts that still matter in the AGENTS.md files, not here.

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
