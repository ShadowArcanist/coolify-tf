# What we test (team only)

The tests prove that the provider does what a user expects against every supported Coolify
version, and that it fails clearly when Coolify or the network does not. This page is the
overview. The rules for writing a test are in [AGENTS.md](../../AGENTS.md) ("Test patterns" and
the sections after it). How to run the tests is in [development.md](development.md).

## Two targets for one test case

Each test case is a function that returns a `resource.TestCase`, and it runs twice:

| Test | Runs against | When |
|---|---|---|
| `TestAcc<Name>_<case>` | a real Coolify | with `TF_ACC=1` (`make testacc`); CI starts a throwaway Coolify for each job |
| `Test<Name>_<case>` | the Coolify emulator (`internal/emulator`): an in-memory copy of Coolify's API, with the rules of its controllers | always (`make test`) |

The emulator makes the tests fast and lets them cause what a real Coolify does only rarely: a
failed read after a create, a 500, a change from a second user at an exact moment. The real
Coolify proves that the emulator is right.

## What each resource must pass (the resource contract)

| Check | Proves |
|---|---|
| create, read | the apply creates the object with the configured values, and the state equals what the API returns |
| idempotent | the next plan is empty |
| update, replace | changes update in place; only create-only fields plan a replace (`Test<Name>_replace`) |
| import | an import by uuid gives the same state as the create |
| delete, disappears | a destroy removes it; an object deleted in the Coolify UI is created again by the next plan |
| sensitive | secrets are sensitive in the schema; secrets that Coolify hides have a write-only pair (`<name>_wo`) |
| accepted | Coolify accepts every request: the emulator fails a test on any 4xx or 5xx except a 404 on GET or DELETE |
| validation | a value that Coolify refuses fails at plan time, with Coolify's own rule (`_validation`) |

## Other kinds of tests

| Kind | What it proves | Where |
|---|---|---|
| Spec contract | every request that the provider sends is in Coolify's OpenAPI spec (method, path, query, body fields); known spec gaps are listed with the controller line | `internal/emulator/spec.go`, `TestRequestsMatchSpec` |
| Coverage | each resource, attribute, data source and action is used by an acceptance test; what is not is listed in `internal/provider/testdata/not-covered.txt` (empty today) | `TestCoverage` |
| Proof | a result works on the server, not only in the API: a deployed app serves its page, a database takes its login, the proxy asks for the basic auth password, a volume is kept or deleted | `TestAccProof_*`, `TestAcc<Database>_login` (only with `COOLIFY_TEST_PROOFS=1`) |
| Race | a change or delete from a second user (the Coolify UI) at an exact moment of an apply ends in a correct state or a clear error, never "Provider produced inconsistent result" | `race_test.go` per package |
| Random | strange and random texts in every free-text attribute: accepted texts come back unchanged, refused texts fail at plan time | `random_test.go` (`COOLIFY_TEST_SEED` repeats a run) |
| Fuzz | parsers and validators never panic and agree with an exact model | `fuzz_test.go` (`make fuzz`) |
| Fault and TLS | broken connections, slow or huge answers, proxy pages, redirects and untrusted certificates end in time with a clear error, and the token never shows | `internal/client/faults_test.go`, `tls_test.go` |
| Refusal | a token without a permission gets Coolify's message (for example `deploy`); the test asks Coolify first whether the token has it | `_noDeploy` tests, `acctest.WithDeploy` |
| Migration | `moved {}` from the community provider keeps the object | `TestAcc{Project,Application,Postgresql,Service}_migration` (CI job "Migration from the community provider") |
| Release files | GoReleaser builds and signs every platform, and the files are what the Terraform Registry reads | CI job "Release build (snapshot)" |

## What CI runs on every push

`.github/workflows/ci.yaml` runs everything above. The acceptance tests run once for each
supported Coolify minor version (v4.5.3, v4.6.0, v4.7.10) and each group of packages
(`.github/scripts/acceptance-packages.sh`), each job with its own throwaway Coolify:

- `databases`, `apps`, `env`, `services`, `rest`: a token with only `read`, `write` and `delete`,
  as the provider documents. A test that needs more calls `acctest.Privileged` and skips here.
- `full`, `full-cloud-hetzner`, `full-cloud-digitalocean`, `full-cloud-vultr`: a token with every
  permission; only the privileged tests (deploys, proofs, secrets, cloud servers).
- `services` also runs with OpenTofu.

Outside services run on the runner, never with a real account: fake cloud and Cloudflare APIs
(`internal/fakeapis`), a registry, Gitea and OpenBao (`.github/scripts/ci-services.sh`). No job
uses a secret, and no test buys a real machine.

## What the tests do not cover

- Real cloud accounts and a real Cloudflare: CI uses fakes that copy their APIs.
- GitHub apps on github.com: the tests use the API shapes, not a real GitHub app.
- Coolify versions before v4.5.1, and coming versions (v4.8): see
  [coolify-versions.md](coolify-versions.md).
