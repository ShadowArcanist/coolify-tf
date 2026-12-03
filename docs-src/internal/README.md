# Internal docs (team only)

Docs for the Coolify team that works on the provider. Users never see them: their docs are
`docs/` (generated) and the Terraform section of the Coolify docs.

## Start here

| Page | What |
|---|---|
| [`development.md`](development.md) | Build and test, the variables of the acceptance tests, and what CI runs and how long it takes. |
| [`testing.md`](testing.md) | What the tests prove, the kinds of tests, and what they do not cover. |
| [`releasing.md`](releasing.md) | Version numbers, change files, how to release, and the one-time setup before the first release. |
| [`coolify-versions.md`](coolify-versions.md) | The supported Coolify versions, what each one has, and how to move to a new one. |
| [`api-coverage.md`](api-coverage.md) | Which API operations the provider leaves out on purpose, and why. |
| [`open-items.md`](open-items.md) | What is still open: provider gaps, Coolify bugs we reported, decisions to make. |
| [`migration.md`](migration.md) | The move from the community providers (`moved {}`): their types and ours. |
| The devkit | A web UI and command line that runs the checks of a resource, the tests and Terraform scenarios against a real Coolify, records every API call, and compares Coolify versions. Optional: `go test` and CI run every check. It becomes open source as `github.com/coollabsio/coolify-terraform-devkit`; clone it next to this repository as `terraform-devkit`. It expects this repository at `../terraform-provider-coolify` or `../coolify-terraform` (else set `DEVKIT_PROVIDER_REPO` in its `.env`). Its README has the setup (Node, aube, an instance and its token in `.env`). AGENTS.md ("Check your work with the devkit") lists its commands. |
| [`../../AGENTS.md`](../../AGENTS.md) | The rules for people and AI agents: how to add a resource, the resource contract, test patterns, Coolify API quirks, CI rules. Read it before you change code. |

## Where things are

| Path | What |
|---|---|
| `main.go` | Starts the provider (`registry.terraform.io/coollabsio/coolify`) and has the `go generate` lines for the docs. |
| `internal/provider/` | The provider: its settings (endpoint, token), the Coolify version check, and the list of every resource, data source and action. |
| `internal/client/` | The API client, written by hand: one file per API area, typed requests and answers, errors, retries. |
| `internal/<area>/` | One package per API area (`application`, `database`, `server`, `env`, ...): its resources, data sources and tests. Each has an `AGENTS.md` with the Coolify facts of that area (routes, controller links, quirks). |
| `internal/actions/` | Terraform actions: deploy, start, stop, restart, validations, run now. |
| `internal/common/` | Code that several areas share: Coolify's validation rules, placement, tags, migration (`moved {}`). |
| `internal/acctest/` | Shared test helpers: provider factories, test configs, the server of the tests, race and random helpers. |
| `internal/emulator/` | The Coolify emulator for the tests: Coolify's API in memory, one file per area. |
| `internal/fakeapis/` | Fake cloud (Hetzner, DigitalOcean, Vultr, Hostinger) and Cloudflare APIs for the acceptance tests in CI. |
| `internal/examples/` | The test that applies or plans every file in `examples/` against Coolify. |
| `api/` | The Coolify OpenAPI spec that the provider is built against (`api/README.md`: tag, commit). |
| `examples/` | The examples of the docs, one folder per resource, data source and action. |
| `docs/` | The generated reference that the Terraform Registry shows. Never edit it: `go generate ./...` writes it. |
| `docs-src/public/` | The hand-written user guides (getting started, troubleshooting, migration). |
| `docs-src/internal/` | These pages. |
| `.changes/` | The change files of the next release (`scripts/change.sh`). |
| `CHANGELOG.md` | The release notes; `scripts/release.sh` writes it. |
| `scripts/` | `change.sh` (add a change file) and `release.sh` (make a release). |
| `.github/workflows/` | `ci.yaml` (every check, on every push), `merge-forward.yaml` (main into the version branches) and `release.yaml` (on a version tag). `actions.lock` pins the actions. |
| `.github/scripts/` | The CI scripts: start a throwaway Coolify, the test services and fakes, the acceptance groups, the release file check. |
| `tools/` | Pinned tools: tfplugindocs, golangci-lint, govulncheck. |
| `.goreleaser.yml`, `terraform-registry-manifest.json` | The release build: platforms, archives, checksums, signature. |
