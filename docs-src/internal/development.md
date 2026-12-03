# Develop the provider (team only)

## Requirements

- [Go](https://go.dev/doc/install) >= 1.26
- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.14 (OpenTofu >= 1.13 for
  the OpenTofu tests)
- For acceptance tests: a Coolify instance with the API enabled and an API token

## Build and test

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

Give your test instance the rate limits of CI (`.github/scripts/coolify-up.sh`): add
`API_RATE_LIMIT=2000` and `API_FAILED_REQUEST_RATE_LIMIT=1000` to its `.env`
(`/data/coolify/source/.env`) and restart Coolify. With the defaults (200 requests and 30 failed
requests per minute) the tests are slow, and on v4.7 and newer the refusal tests block the token
for 1 to 15 minutes.

Some acceptance tests need more than a `read`/`write`/`delete` token or an outside account. They
skip unless these optional variables are set. CI sets them for the jobs that need them
(`.github/scripts/coolify-up.sh`, `fake-apis.sh`, `ci-services.sh`); outside CI, set them yourself:

| Variables | Turn on |
|---|---|
| `COOLIFY_TEST_SSH_HOST`, `COOLIFY_TEST_SSH_KEY` (base64) | servers: a host Coolify can reach over SSH |
| `COOLIFY_TEST_SERVER=<name>` | the server that the tests read, validate and deploy to, when the instance has no server named `localhost` (the server Coolify runs on) or it is too small |
| `COOLIFY_TEST_DEPLOY=1` | tests whose token needs the `deploy` permission (deploys, file content, log drains, ...). Without it, the steps that expect a `deploy` refusal ask Coolify first (`GET /deploy`) and skip when the token can deploy |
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
| `COOLIFY_TEST_MIGRATION=1` | the move from the community provider `coolify-terraform/coolify` (downloads it from the Registry) |
| `COOLIFY_TEST_GITEA_APP`, `COOLIFY_TEST_GITEA_REPOSITORY` | the Gitea app data source and the `gitea_app` application source |
| `COOLIFY_TEST_GITHUB_APP` (name), `COOLIFY_TEST_GITHUB_REPOSITORY` (owner/name) | the `github_app` application source and the GitHub repository/branch data sources |
| `COOLIFY_TEST_READ_SENSITIVE=1` | reading generated database passwords and connection URLs (`read:sensitive`) |

## CI

Every push to `main` or a version branch (`v4.8.x`) runs `.github/workflows/ci.yaml`: 39 jobs in about
**30-35 minutes**. That is normal. The jobs run in three stages:

| Stage | Jobs | Time of a job |
|---|---|---|
| 1. At once | build, lint and generated files; known vulnerabilities; workflows and scripts; release build (snapshot) | 1-7 min |
| 2. After the build | emulator tests on Terraform 1.14 to 1.17 and OpenTofu 1.13; fuzz tests | 7-13 min |
| 3. After the emulator tests | acceptance tests: 9 groups x 3 Coolify versions + OpenTofu; migration | 6-11 min |

Each acceptance job starts its own Coolify first (about 1.5 min). The account runs only a
limited number of jobs at the same time, so some acceptance jobs wait a few minutes for a free
runner: "Queued" on the run page is normal. A new push to `main` cancels the run of the push
before.

When a job fails, the run page has a summary per package with the failed tests, their first
error lines and the `COOLIFY_TEST_SEED` of a random test. "Show the Coolify logs" has the logs of
the throwaway Coolify. What each test proves: [testing.md](testing.md).

Rules for the team and for AI agents: [AGENTS.md](../../AGENTS.md).
