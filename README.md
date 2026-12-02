# Terraform Provider for Coolify

The official [Terraform](https://www.terraform.io) provider for [Coolify](https://coolify.io).
It manages Coolify resources through the [Coolify API](https://coolify.io/docs/api-reference/authorization).

Status: in testing, not published yet. Supports Coolify v4.5.1 to v4.7.10 (the API spec of the newest is in
[`api/`](api/)); items that need a newer Coolify than the instance runs fail at plan time.

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.14 or [OpenTofu](https://opentofu.org/docs/intro/install/) >= 1.13.
  OpenTofu has no `action` blocks yet: with OpenTofu the provider's actions (deploy, start, stop,
  restart, validate, run a backup or a task) do not work, so resources are created but not
  deployed. Use Terraform for them, or run them in Coolify.
- [Go](https://go.dev/doc/install) >= 1.26 (only to build the provider)
- A Coolify instance with the API enabled and an API token

## Using the provider

```hcl
terraform {
  required_providers {
    coolify = {
      source = "coollabsio/coolify"
    }
  }
}

provider "coolify" {
  endpoint = "https://coolify.example.com/api/v1"
  # token: set the COOLIFY_TOKEN environment variable instead of writing it here.
}
```

| Setting    | Environment variable | Description                                                   |
|------------|----------------------|---------------------------------------------------------------|
| `endpoint` | `COOLIFY_ENDPOINT`   | Base URL of the Coolify API, including `/api/v1`.             |
| `token`    | `COOLIFY_TOKEN`      | API token (Keys & Tokens > API tokens in the Coolify UI).     |
| `allow_insecure` | `COOLIFY_ALLOW_INSECURE` | Allow an `http` endpoint on another machine (refused without it). |

See [`docs/`](docs/) for every resource, data source and action (`docs/actions/`: deploy, start,
stop, restart, validations and run-now operations, for Terraform >= 1.14), and the guides:
[Getting started](docs/guides/getting-started.md), [Troubleshooting](docs/guides/troubleshooting.md)
and [Migrate from the community providers](docs/guides/migrate-from-community-providers.md).

## Documentation

| Where | What |
|---|---|
| [`docs/`](docs/) | The generated reference and guides, as the Terraform Registry shows them (do not edit by hand). |
| [`docs-src/public/`](docs-src/README.md) | The sources of the guides. |
| [`docs-src/internal/`](docs-src/internal/README.md) | Team docs: the work plan, the release process, decisions. |
| [`AGENTS.md`](AGENTS.md) and `internal/<package>/AGENTS.md` | Rules, tests and the Coolify API facts, for the team and its agents. |

## Report a bug

Use the [bug report form](../../issues/new/choose) of this repository, with the provider, Coolify
and Terraform versions, the smallest configuration that shows the bug, and the debug log
(`TF_LOG=DEBUG`), without secrets. Report a vulnerability privately: see [SECURITY.md](SECURITY.md).

## Contributing

Only the Coolify team changes this repository; pull requests from outside the team are closed
without a review. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Developing the provider

```shell
make build     # go build ./...
make test      # unit tests and tests against the Coolify emulator (no instance needed)
make testacc   # acceptance tests against a real Coolify instance (see below)
make generate  # format examples and regenerate docs/
make lint      # golangci-lint, pinned in tools/golangci-lint
```

Acceptance tests create and delete real resources (names start with `tfacc-`). They need:

```shell
export COOLIFY_ENDPOINT=https://coolify.example.com/api/v1
export COOLIFY_TOKEN=...   # never commit this
make testacc
```

Some acceptance tests need more than a `read`/`write`/`delete` token or an outside account. They
skip unless these optional variables are set (CI sets only the SSH pair; outside CI, the server tests
skip without it):

| Variables | Turn on |
|---|---|
| `COOLIFY_TEST_SSH_HOST`, `COOLIFY_TEST_SSH_KEY` (base64) | servers: a host Coolify can reach over SSH |
| `COOLIFY_TEST_SERVER=<name>` | the server that the tests read, validate and deploy to, when the instance has no server named `localhost` (the server Coolify runs on) or it is too small |
| `COOLIFY_TEST_DEPLOY=1` | tests whose token needs the `deploy` permission (deploys, file content, log drains, ...) |
| `COOLIFY_TEST_PRIVILEGED=skip` or `only` | CI only: `skip` skips the tests that need more than read, write and delete; `only` runs nothing else (the CI group with every permission) |
| `COOLIFY_TEST_SEED=<n>` | repeats a random-input run: every random test logs the seed it used |
| `COOLIFY_TEST_RANDOM=<n>` | the number of random texts per attribute in the random tests (and all strange texts); default 20 on the emulator, 3 against a real Coolify |
| `COOLIFY_TEST_RANDOM_QUICK=1` | the emulator's random tests at the size of a real-Coolify run (CI uses it on all but the newest Terraform) |
| `COOLIFY_TEST_FAKE_CLOUDS=1` | CI only: the cloud and Cloudflare tests run against the fake APIs of `internal/fakeapis` (all clouds, exact catalogs) |
| `COOLIFY_TEST_FAKE_APIS_URL` | CI only: the admin address of the fake APIs, for tests that check what Coolify sent to a cloud |
| `COOLIFY_TEST_SECRET_MANAGER_API_URL` | the secret manager's API as the test process reaches it (default: `_BASE_URL`), for tests that write their own secrets |
| `COOLIFY_TEST_PROOFS=1` | tests that prove results (a deployed application serves its page, a database takes its login): needs every permission, Coolify's localhost server on this machine and `docker` for the test user |
| `COOLIFY_TEST_WRITE_SENSITIVE=1` | instance email settings (`write:sensitive`) |
| `COOLIFY_TEST_CLOUD_PROVIDER`, `COOLIFY_TEST_CLOUD_TOKEN` | cloud tokens and cloud catalogs (a read-only cloud token is enough) |
| `COOLIFY_TEST_CLOUD_SERVERS=1` | cloud servers: **buys machines** (with the two variables above) |
| `COOLIFY_TEST_CLOUDFLARE_TOKEN`, `COOLIFY_TEST_CLOUDFLARE_ZONE`, `COOLIFY_TEST_DNS_ADDRESSES` | integration tokens and DNS records |
| `COOLIFY_TEST_REGISTRY`, `COOLIFY_TEST_REGISTRY_USERNAME`, `COOLIFY_TEST_REGISTRY_PASSWORD` | server registry logins (also needs `COOLIFY_TEST_DEPLOY=1`) |
| `COOLIFY_TEST_SECRET_MANAGER_TYPE`, `_TOKEN`, `_BASE_URL`, `_CLIENT_ID`, `_SETTINGS`, `_KEY` | secret manager sources (Doppler, Infisical, Vault) |
| `COOLIFY_TEST_MIGRATION=1` | the move from the real coolify-terraform provider (downloads it from the Registry) |
| `COOLIFY_TEST_GITEA_APP`, `COOLIFY_TEST_GITEA_REPOSITORY` | the Gitea app data source and the `gitea_app` application source |
| `COOLIFY_TEST_GITHUB_APP` (name), `COOLIFY_TEST_GITHUB_REPOSITORY` (owner/name) | the `github_app` application source and the GitHub repository/branch data sources |
| `COOLIFY_TEST_READ_SENSITIVE=1` | reading generated database passwords and connection URLs (`read:sensitive`) |

Rules for contributors (and AI agents) are in [AGENTS.md](AGENTS.md).
