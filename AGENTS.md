# AGENTS.md

Rules for AI agents (and humans) who write code in this repository: the official
Terraform provider for [Coolify](https://coolify.io).

The team docs (build, test, release, what is still open) start at
[`docs-src/internal/README.md`](docs-src/internal/README.md). What is still open:
[`docs-src/internal/open-items.md`](docs-src/internal/open-items.md); remove an item when you finish it.

Each package under `internal/` except `client`, `provider` and `acctest` has its own `AGENTS.md`
with the facts of its area; read it when you work there. This file has the rules for all areas.
Put the facts of a new resource in the `AGENTS.md` of its package (a new package gets a new one).

## Ground rules

- Source of truth is the Coolify API at the tag in [`api/README.md`](api/README.md)
  (now `v4.7.10`): the spec [`api/openapi.json`](api/openapi.json) and, when the spec is
  unclear or wrong, the Coolify source at that tag
  (`routes/api.php`, `app/Http/Controllers/Api/*.php`, `app/Models/*.php`,
  `bootstrap/helpers/api.php`, `app/Support/ValidationPatterns.php`).
  Read the controller before you model a resource. Link the lines you relied on in the
  `AGENTS.md` of the package (or in an emulator comment).
- Never copy code from community Coolify providers. Write it fresh.
- Never put secrets in the repository: no tokens, no `.env`, no Terraform state.
  The provider reads secrets only from its configuration or the environment.
- Keep it simple: hand-written resources, plain Go, no code generators, no helper
  layers "for later". Copy the shape of `coolify_project` for a new resource.
- Commits: one-line conventional subject with a scope, `type(scope): summary`
  (`feat(server): add the coolify_server resource`), no body, no trailers. Types: `feat`, `fix`,
  `docs`, `test`, `ci`, `refactor`, `chore`, `build`. Scope: the resource without `coolify_` in
  kebab case (`project`, `private-key`, `project-environment`, `server`, `application-env`) or the
  area: a package (`client`, `provider`, `emulator`, `common`, `acctest`, `actions`, `examples`,
  `fake-apis`), `acceptance`, `data-sources`, `api` (`api/`), `agents` (the AGENTS.md files),
  `internal` (`docs-src/internal`), `guides` (`docs-src/public`), `readme`, `changelog`, `scripts`
  (`scripts/`, `.github/scripts/`), `workflows` (`.github/workflows/`; the history also has `ci`,
  but `workflows` more often), `release`, `deps`, `tools`, `repo`. Every commit
  is signed (`git commit -S`, or `commit.gpgsign=true`) and must pass `go build ./...`.
- Push straight to `main`; there are no pull requests. CI runs on every push.
- Branches: work for the released Coolify versions goes to `main`; work for a coming Coolify
  version goes to its branch (`v4.8.x`). The merge forward from `main` into the version branches
  is automatic (`.github/workflows/merge-forward.yaml`). See
  [releasing.md](docs-src/internal/releasing.md#branches).

## Stack

| What | Version | Where |
|---|---|---|
| Go | 1.26 (`go.mod`) | `toolchain` in `go.mod` names the newest Go patch: CI and releases build with it (security fixes, and the fuzz deadline fix of Go 1.27, go.dev/issue/75804); raise it when govulncheck reports the standard library |
| terraform-plugin-framework | v1.19 | provider, resources |
| terraform-plugin-framework-validators | v0.19 | plan-time validation |
| terraform-plugin-testing | v1.16 | acceptance and emulator tests |
| tfplugindocs | v0.25 | `docs/`, pinned in `tools/go.mod` (Go `tool` directive) |
| golangci-lint | v2.15 | pinned in `tools/golangci-lint/go.mod` (own module, as upstream recommends) |
| govulncheck | v1.10 | pinned in `tools/govulncheck/go.mod` (own module) |
| Terraform CLI | >= 1.14 for users: CI tests the newest patch of 1.14 to 1.17 and OpenTofu 1.13 (`.github/workflows/ci.yaml`); keep this, the docs (`docs-src/public`, the Coolify docs) and the test matrix in step | tests use the `terraform` on `PATH` (`TF_ACC_TERRAFORM_PATH` for OpenTofu) |

## Layout

```
main.go                      provider server + go:generate directives (docs)
api/openapi.json             Coolify OpenAPI spec, unchanged copy (see api/README.md)
internal/client/             hand-written typed API client
  client.go                  Config, New, do(): auth, JSON, User-Agent, X-Devkit-Run/-Test
  errors.go                  APIError (status + message + field errors), IsNotFound
  projects.go                one file per API area: types + methods (private_keys.go, ...)
internal/provider/           provider schema, Configure (endpoint, token, version check), the list of
                             resources and data sources
internal/<domain>/           one package per API area, e.g. project, privatekey, server, application,
                             database, service, env, tag (new areas get a new package)
  <name>_resource.go         one file per resource
  <name>_data_source.go      one file per data source (lookups by uuid or name)
  *_test.go                  package <domain>_test: test cases, run against real Coolify and the emulator
  export_test.go             only when the tests need an unexported name: a small test view of it
  doc.go                     package comment
  AGENTS.md                  facts of the area: routes, Coolify API quirks, test needs
internal/common/             shared by several domains: validators (Coolify's rules), placement,
                             limits, the tags set, value helpers (Known*Pointer, Values, NullValue)
internal/acctest/            shared test helpers: ProviderFactories, PreCheck, Client, ErrorText,
                             CheckRequiresReplace, emulator setups, configs that other domains build on
internal/emulator/           Coolify emulator: in-memory Coolify API for tests (httptest); emulator.go
                             has routing and shared checks, one file per API area (its AGENTS.md
                             names the area file of each)
internal/fakeapis/           fake cloud (Hetzner, DigitalOcean, Vultr, Hostinger) and Cloudflare APIs for
                             the acceptance tests in CI (not the emulator: it copies Coolify)
examples/                    examples used by the docs
docs/                        generated, do not edit by hand (the Registry's layout)
docs-src/public/guides/      guide templates for users (become docs/guides/ and the Coolify docs)
docs-src/internal/           team docs: development, testing, releasing, Coolify versions, open items
.changes/                    change files of the next release (scripts/change.sh)
scripts/                     change.sh, release.sh
.github/ISSUE_TEMPLATE/      bug report and feature request forms (outside PRs are not accepted)
tools/                       pinned tools (tfplugindocs, golangci-lint, govulncheck)
```

## Provider configuration

| Attribute | Env | Notes |
|---|---|---|
| `endpoint` | `COOLIFY_ENDPOINT` | Full base URL ending with `/api/v1` (checked). Config wins over env. `http` off this machine is refused unless `allow_insecure`. |
| `token` | `COOLIFY_TOKEN` | Sensitive. Prefer the env var. |
| `allow_insecure` | `COOLIFY_ALLOW_INSECURE` | Bool. Allows `http` to another machine; config wins over env. |
| | `DEVKIT_RUN` | Optional. Sent as `X-Devkit-Run` header so the devkit can group recorded calls. |
| | `DEVKIT_TEST` | Optional. Sent as `X-Devkit-Test` header: the test that made the call. `acctest.PreCheck` sets it in a devkit run. |

The client sends `Authorization: Bearer <token>`, `Accept: application/json`,
`Content-Type: application/json` (with a body) and
`User-Agent: terraform-provider-coolify/<version>`.

## How to add a resource

1. Read the controller methods for create, get, update and delete at the pinned tag.
   Write down: the `$allowedFields` of create and update, the validation rules,
   what create returns, what GET returns (and what it hides), status codes.
   Put these facts, with the controller links, in the `AGENTS.md` of the package.
2. Client (`internal/client/<area>.go`):
   - a response struct with only the fields the provider uses,
   - a `Create…Request` and `Update…Request` struct with **exactly** the fields that
     endpoint accepts (they differ: e.g. create often takes `project_uuid`, update does not),
   - methods that call `c.do(...)`.
   - Add the operation ids to `TestRequestsMatchSpec` in `internal/client/client_test.go`.
     If the spec is wrong and the controller accepts a field the spec lacks, add it to
     `client.SpecMissingFields` (`internal/client/spec.go`) with the controller line.
3. Resource (`internal/<domain>/<name>_resource.go`, a new package for a new API area), copy
   `internal/project/project_resource.go`. Shared parts come from `internal/common`; a test
   that needs another domain's config uses `internal/acctest` (put it there if it is missing).
   - `uuid`: Computed + `UseStateForUnknown()`.
   - Fields the API cannot change after create: `RequiresReplace()`.
   - Secrets: `Sensitive: true`. When Coolify hides a secret (without `read:sensitive`), keep it
     from the plan or state, and add a write-only pair `<name>_wo` + `<name>_wo_version` like
     `coolify_private_key`.
   - Create: POST, then save the plan with the new uuid in the state **before** the GET, then
     GET by uuid and set state from the GET (create returns only `{uuid}`). If the GET fails,
     Terraform keeps the resource (tainted) instead of leaving it in Coolify unknown.
     Test it like `TestProject_readBackFails`.
   - Read: GET; `client.IsNotFound(err)` means `resp.State.RemoveResource(ctx)`.
   - Update: PATCH with only update-allowed fields, then GET.
   - Delete: DELETE; treat 404 as success.
   - Import: `ImportStatePassthroughID` on `uuid`.
   - Normalise what Coolify normalises (see quirks), so the second plan is empty.
   - An item that a Coolify newer than `client.MinimumVersion` added: `common.RequireVersion`
     (resource) or `common.RequireAttributeVersions` (attribute), and `acctest.SkipBelow` in its
     acceptance tests (see "Coolify versions").
4. Register it in `CoolifyProvider.Resources` (`internal/provider/provider.go`).
5. Coolify emulator: add the endpoints to `internal/emulator/` (a new `<area>.go` and a route in
   `emulator.go`), copying the controller (allowed fields, validation messages, status codes,
   answer shapes).
6. Tests (`<name>_resource_test.go`, `package <domain>_test`), see below. A free-text attribute
   also gets a field in the `random_test.go` of the package (`acctest.RandomSteps`).
7. Example `examples/resources/coolify_<name>/resource.tf`, `import.sh` and `import-by-string-id.tf`
   (an `import` block), then `go generate ./...`. When the example must apply, refers to objects
   that it does not declare, needs a newer Coolify or cannot run, add a line or a fixture in
   `internal/examples` (its `AGENTS.md`).
8. A change file: `scripts/change.sh feature <name> "**New Resource:** \`coolify_<name>\`"`
   (every change that a user notices gets one; never edit `CHANGELOG.md` by hand).
9. Update `docs-src/internal/open-items.md`. When you leave out an API operation, add it with the
   reason to `docs-src/internal/api-coverage.md` and to the devkit's `spec/ignore.json`.
10. Run the checks in "Before you commit".

## Resource contract

Every resource must pass these checks. The devkit shows them per resource.

| Check | Proves | How the test proves it |
|---|---|---|
| create | apply creates it with the config values | step with `plancheck.ExpectResourceAction(..., Create)` + state checks + compare with a GET |
| read | state equals what the API returns | `ConfigStateChecks` on every attribute, `testCheck…MatchesAPI` |
| idempotent | second plan is empty | framework plan after apply + `PostApplyPostRefresh: ExpectEmptyPlan()` |
| update | updatable fields update in place | step with `ExpectResourceAction(..., Update)`, uuid unchanged (`statecheck.CompareValue`) |
| replace | create-only fields plan a replace, all others update in place | `acctest.CheckRequiresReplace(t, schema, <create-only fields>)` in `Test<Name>_replace`; with such fields also a step with `ExpectResourceAction(..., DestroyBeforeCreate)` |
| import | import by uuid equals the created state | `ImportState` + `ImportStateVerify` + `ImportStateVerifyIdentifierAttribute: "uuid"` |
| delete | destroy removes it, GET is 404 after | `CheckDestroy` expects `client.IsNotFound` |
| disappears | deleted in the UI means plan creates it again | `Check` deletes it via API, `ExpectNonEmptyPlan: true`, plan action Create |
| sensitive | secrets are marked sensitive | `Sensitive: true` in the schema, schema unit test |
| accepted | the API accepts every request | the Coolify emulator fails the test on any 4xx/5xx except 404 on GET/DELETE; the devkit proxy does the same for real runs |

## Test patterns

- Each scenario is a function that returns a `resource.TestCase`, e.g. `testProjectBasic(t)`.
  It runs twice:
  - `TestAcc<Name>_<case>` with `resource.Test`: real Coolify, needs `TF_ACC=1`,
    `COOLIFY_ENDPOINT`, `COOLIFY_TOKEN`. Skipped otherwise.
  - `Test<Name>_<case>` with `resource.UnitTest` after `emulator.New(t)` (or
    `acctest.NewDestinationTestEmulator(t)` when the case needs the localhost server): the Coolify
    emulator, always runs with `go test ./...`.
  The case reads endpoint and token from the environment, so the same steps hit both.
- Case names: `_basic` (create, read, idempotent, delete), `_update`, `_replace`, `_import`,
  `_disappears`. `_replace` is a schema test (`acctest.CheckRequiresReplace`) when the resource has no
  create-only fields. Extra tests: `_validation`, `_schema`, `_readBackFails` (emulator,
  `emu.FailNextReadBack()` and `emu.Count(kind)`).
- Data sources: `Test(Acc)<Name>DataSource_basic` (by uuid and by name, equal to the resource)
  and `_notFound` (unknown name, two objects with one name, wrong lookup attributes). Names are
  not unique in Coolify: a name lookup lists and needs exactly one match (`common.FindByName`). The
  destroy at the end of a test runs with the last step's config, so keep a failing data source
  out of the last step.
- Names of real resources start with `tfacc-` (`tfacctest.RandomWithPrefix("tfacc")`, HashiCorp's
  `helper/acctest` imported as `tfacctest`) so leftovers are easy to find and delete.
- Checks that call the API use `acctest.Client(t)` (same env as the provider).
- The Coolify emulator copies Coolify: if you change it, cite the controller lines in a comment.
- Commands:
  ```shell
  go test ./... -count=1 -timeout=15m                      # unit + emulator tests
  TF_ACC=1 go test ./internal/... -run TestAccProject -count=1 -v      # real Coolify
  ```

### Contract and coverage tests

- Contract: at the end of every emulator test, each request that the provider sent must be one
  that `api/openapi.json` has (`internal/emulator/spec.go`): method and path (the spec's
  templates; the one with the most fixed parts wins), each query parameter, each top-level body
  field. The spec is not exact: the exceptions are `client.SpecMissingFields` (body fields, by
  operation id), `specMissingQuery` and `specMissingRoutes`, each with the controller line at the
  tag. A new route or field that the spec lacks needs such an entry, or the emulator tests fail.
- Coverage: `TestCoverage` (`internal/provider/coverage_test.go`) pins what no acceptance test
  reaches in `internal/provider/testdata/not-covered.txt` (`coolify_x`, `coolify_x.attr`,
  `data.coolify_x`, `action.coolify_x`). It reads the string literals reachable from each
  `TestAcc*` function; `TestAcc<Name>_<case>` counts for `coolify_<name>`; required attributes
  count, computed-only ones do not. A config built from parts names what it covers in a comment
  line: `// covers: coolify_x.attr, data.coolify_y;`. When the list changes, add an acceptance
  test, or run `UPDATE_SNAPSHOTS=1 go test ./internal/provider/ -run TestCoverage` and commit the
  file. The check is static: it also counts tests that skip in CI without credentials.

### Proof tests

- They check that a result works on the server, not only that the API took it:
  `TestAccProof_application` (actions: a deployed Dockerfile app serves its `GREETING` at host
  port 18480, an env change shows only after the next deploy, a scheduled task writes a file
  that nginx serves, `coolify_stop` closes the port) and `TestAcc<Postgresql|Redis>_login`
  (database: a public database started with `coolify_start` takes the login on port 54329 /
  56379 with a client of the same image, `docker run --rm --network host`, refuses a wrong
  password, and closes the port with `is_public = false`), `TestAccServerProxy_configuration`
  (serversetting: a YAML comment added to the localhost server's proxy configuration shows in
  `/data/coolify/proxy/docker-compose.yml`, read with a container of the `coolify` image, and goes
  away after the restore; the proxy is never restarted), `TestAccProof_basicAuth` (actions: the
  proxy of the localhost server on port 80 asks for the basic auth password of a deployed
  application, Host header set, no DNS) and `TestAccPostgresql_deleteVolumes` (database:
  `docker volume ls` shows the volume kept by the default destroy and removed with
  `delete_volumes = true`).
- They run only with `COOLIFY_TEST_PROOFS=1` (`acctest.RequireProofs`): every permission,
  Coolify's localhost server is the test machine (ports at the endpoint's host,
  `acctest.ServerHost`) and `docker` works for the test user. CI sets it in the `full` groups.
  On the emulator the steps run and the proof checks do nothing.
- Wait with `acctest.WaitFor` (bounded, 3 s interval), never with a sleep without a limit;
  `acctest.UsableLocalhost` validates a new instance's localhost server before a deploy.
- An `action_trigger` in a resource whose action refers to that same resource fails when the
  resource changes in a later step ("action reference cycle"): trigger it from a
  `terraform_data` whose `input` is the uuid.

### Fault and TLS tests

- `internal/client/faults_test.go` runs the client against raw TCP servers on loopback: broken
  connections, short or endless bodies, a server that never answers or drips, proxy pages,
  invalid or empty JSON, a 429 storm, redirects. Every request must end in time with an error
  that starts with `METHOD /path:` and never shows the token.
- Rules the client keeps: redirects are never followed (a 3xx is an error that names the
  Location); the token goes out only in `Authorization: Bearer …`, and `client.New` refuses one
  that no header can carry (`client.ErrInvalidToken`, reported on `token`); a 2xx answer must
  be JSON (`checkJSON`; `/version` is plain text); a timeout says "no answer in <timeout>" and,
  for a change, that Coolify may still do it; an answer over 32 MiB is an error with its status.
- The client logs each request with `tflog.Debug` (method, path, status, time, attempt) and a 429
  retry with `tflog.Info`; never the token or a body (`TestClient_logsRequests`).
- Tests that set `requestTimeout`, `maxResponseSize` or `retryBackoff` put them back in
  `t.Cleanup` and must not use `t.Parallel`.
- `internal/client/tls_test.go` makes a private CA with Go's crypto: a server with its
  certificate is refused; on Linux a copy of the test binary trusts it through `SSL_CERT_FILE`.
  The provider never skips TLS verification: `allow_insecure` only allows `http`.

### Race tests

- `Test<Name>_race<Case>` / `TestAcc<Name>_race<Case>` (`race_test.go` per package) change or
  delete an object from a second side at an exact point of an apply. `acctest.Outside(t)` is that
  side (User-Agent `emulator.OutsideUserAgent`, not counted by hooks). Hooks
  (`internal/emulator/hooks.go`): `Before`/`After` the n-th request of a method and path regexp
  (counted from the call, so register them in `PreConfig`); the emulator has them
  (`emu.Hooks()`), `acctest.RaceProxy(t)` puts them in front of a real Coolify. A hook that never
  runs fails the test.
- Cases (`acctest.RaceTarget` + `acctest.Race`/`RaceEmulated`): PlanApply, PlanApplyDeleted,
  CreateReadBack, CreateDeleted, UpdateReadBack, UpdateDeleted, Destroy. Invariants: the apply
  succeeds, state == config and the next plan is empty; or it fails with a clear error and the
  state holds only what Coolify has; a deleted object gives "not found" and the next plan creates
  it. Never "Provider produced inconsistent result": `provider.NewServer` compares plan and new
  state after every apply and reports "<type>: Coolify has other values than planned"
  (`acctest.ChangedInCoolify`), naming both causes (someone else changed it, or a provider bug).
  Updates that send only changed fields end in that error (`PlanApplyFails`).
- Two writers: a 409 (or the 500 of a duplicate volume name) names the import ID
  (`common.AlreadyExists`); a second configuration runs in a subtest (`acctest.RunCase`) and ends
  with a `removed` block (`destroy = false`); `Project_raceConcurrentApply` holds the first apply's
  PATCH answer while a second apply runs. `_raceMany` tests create, update and delete 10-30
  objects on one parent in one apply.
- `_raceChangingUI` (`acctest.ChangingUI`): a bounded goroutine changes the object around the
  update; `acctest.ChangingUIErrors` accepts only the clear error; the tests never assert who
  wins.
- Coolify facts: a new normal application variable gets a preview copy that stays when the
  normal one is deleted (a preview create of the key answers 409, so `is_preview` cannot flip on
  one key); v4.7.10 locks env inserts per key (a simultaneous second create answers 500),
  v4.5/v4.6 can store a key twice; volume names are unique per parent (500, no check); tag
  creates are race-safe.

### Random and fuzz tests

- `Test<Name>_random` / `TestAcc<Name>_random` (`random_test.go` in project, tag, privatekey,
  env, application, scheduledtask, server) send `acctest.StrangeTexts`, length edges and random
  texts (`acctest.RandomText`) through `acctest.RandomSteps`. A text that the attribute's
  validators accept must apply, give an empty plan and come back unchanged in the state and
  from the API; a text that they refuse must fail at plan time. Emulator: all strange texts and
  20 random ones; real Coolify: 8 strange and 3 random. `COOLIFY_TEST_RANDOM=<n>` sets the
  random count (and uses all strange texts). `COOLIFY_TEST_RANDOM_QUICK=1` gives the emulator
  the size of a real Coolify run; the CI emulator jobs use it except on the newest Terraform. A
  new free-text attribute gets a field there.
- Repeat a failure: copy `COOLIFY_TEST_SEED=<n>` from the log and run
  `COOLIFY_TEST_SEED=<n> go test ./internal/<pkg>/ -run '^Test<Name>_random$' -v` (add `TF_ACC=1`
  and `TestAcc` for a real Coolify).
- Quote configuration values with `acctest.HCLString`, never `%q` (HCL needs `$${`, `%%{` and
  `\u` escapes). Terraform normalizes every string to NFC, so generated texts are NFC.
- Fuzz tests: `func FuzzX` in `fuzz_test.go`; `go test ./...` runs only their seed corpus,
  `make fuzz FUZZTIME=30s` fuzzes every target (CI job `fuzz`). A failing input lands in
  `internal/<pkg>/testdata/fuzz/FuzzX/<hash>`: commit it as a regression seed with the fix and
  repeat it with `go test ./internal/<pkg>/ -run 'FuzzX/<hash>'`.
- Rules the random tests found: `common.Trimmed()` follows Laravel's `Str::trim` (more than Go's
  `\s`: no-break and other Unicode spaces, `\v`, NUL, invisible characters); domains need a host
  with a dot and only the ASCII characters that FILTER_VALIDATE_URL keeps, without
  `` ` $ ; & | < > ( ) \ ``; a varchar(255) column needs `common.Characters(1, 255)` even where
  the controller checks only `string` (Coolify answers 500).

## Coolify API quirks (v4.7.10)

Links point to the Coolify source at the tag. Check them again when the tag changes.
The quirks of one area (routes, fields, answers, test needs) are in the `AGENTS.md` of its package.

1. **Unknown fields are rejected.** Create and update compare the request keys with
   `$allowedFields` and answer `422 {"message":"Validation failed.","errors":{"<field>":["This field is not allowed."]}}`.
   Send only allowed fields; never send computed or read-only fields back.
   [ProjectController.php#L242-L274](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L242-L274),
   same pattern in every controller (e.g. `$allowedFields` in
   [ApplicationsController.php#L1617](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1617)).
2. **Create returns only the uuid.** `201 {"uuid": "..."}`; read the object with a GET
   after create. Update often answers `201` (not 200) with a partial object; also GET after.
   [ProjectController.php#L276-L282](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L276-L282),
   [#L399-L403](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L399-L403).
3. **Request bodies must be non-empty JSON.** No `Content-Type: application/json`, invalid
   JSON or `{}` answer 400 (`"Empty JSON."`). An update must send at least one field.
   [bootstrap/helpers/api.php#L502-L525](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/api.php#L502-L525).
4. **Strings are trimmed and `""` becomes `null`** (Laravel `TrimStrings` and
   `ConvertEmptyStringsToNull` run on every request).
   [app/Http/Kernel.php#L67-L68](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Kernel.php#L67-L68).
   On top, `name` and `description` of several models go through `strip_tags`. Since v4.7 a
   `null` description stays `null`; older versions stored it as `""`.
   [HasSafeStringAttribute.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Traits/HasSafeStringAttribute.php).
   So: model "no value" as null in Terraform, map `""` from the API to null, and reject
   `""` in config (`stringvalidator.LengthAtLeast(1)`), otherwise plans never settle. Add
   `common.Trimmed()` (`internal/common/validators.go`) to every string that Coolify returns: a value with whitespace
   around it comes back trimmed and the apply fails with "Provider produced inconsistent result".
   Copy Coolify's rules into plan-time validators, so users see the error before any request:
   `common.NameRules()` for fields with `ValidationPatterns::nameRules()`, `common.DescriptionRules()`
   for `descriptionRules()`, `common.Characters(min, max)` for Laravel's `min`/`max` (it counts characters;
   `stringvalidator.LengthBetween` counts bytes).
5. **Some fields are base64 in the request.** The API rejects plain text with
   422 `"The <field> should be base64 encoded."`:
   `dockerfile` ([ApplicationsController.php#L2538-L2555](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L2538-L2555)),
   `custom_labels` ([#L5496-L5514](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5496-L5514)),
   `custom_nginx_configuration` ([#L1723-L1731](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1723-L1731)),
   service `docker_compose_raw` ([ServicesController.php#L748-L761](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L748-L761), update [#L1298-L1311](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1298-L1311)).
   Careful: the application endpoints check `docker_compose_raw` as a plain string
   ([ApplicationsController.php#L1659-L1672](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1659-L1672)),
   and `custom_labels` is stored base64 again ([#L5514](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5514)).
   Let users write plain text in HCL, encode in the provider, and check per field what GET
   returns before you compare it with state.
   Field errors of these checks are a single string, not a list; `APIError` handles both.
6. **Sensitive fields are hidden unless the token may read them.** The token needs `root` or
   `read:sensitive`, and the user must be admin/owner of the team (all secrets) or have the
   `viewSensitive` permission on that resource. Server secrets (Sentinel token, proxy
   configuration) need a token that covers the whole team ([ApiSensitiveData.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Middleware/ApiSensitiveData.php)).
   Otherwise GET leaves out e.g. `custom_labels`, `dockerfile`, `docker_compose_raw`,
   webhook secrets, `http_basic_auth_password`, env `value`/`real_value`
   ([ApplicationsController.php#L130-L172](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L130-L172)).
   Env values with `is_shown_once` are always hidden, and the lock is permanent: sending
   `is_shown_once: false` does not unlock it (a new value still replaces the locked one). In Read, keep the state value when the
   API does not return such a field; never set it to null. Mark them `Sensitive`.
7. **Env vars are addressed by key; only bulk upserts.** `POST /applications/{uuid}/envs` answers 409
   "Environment variable already exists. Use PATCH request to update it."
   ([#L4707-L4715](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4707-L4715));
   `PATCH /applications/{uuid}/envs` updates the env with the given `key` and answers 404
   "Environment variable not found." when the key does not exist (no env id in that path) ([#L4309-L4393](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4309-L4393));
   `PATCH /applications/{uuid}/envs/bulk` creates or updates by key
   ([#L4471-L4590](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4471-L4590)).
   Keys are normalised (trimmed, spaces to `_`). Preview and normal envs are separate.
8. **GitHub/GitLab apps use integer ids, not uuids.** Routes are
   `/github-apps/{github_app_id}` and `/gitlab-apps/{gitlab_app_id}` with the numeric
   database id ([routes/api.php#L336-L346](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L336-L346),
   `GithubApp::where('id', $github_app_id)` in [GithubController.php#L594](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/GithubController.php#L594),
   `GitlabApp::where('id', $gitlabAppId)` in [GitlabController.php#L37-L42](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/GitlabController.php#L37-L42));
   `app_id` and `installation_id` are `required|integer`
   ([GithubController.php#L226](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/GithubController.php#L226)).
   Use `types.Int64` for them. Applications still reference the app by `github_app_uuid`.
9. **Deploys are async.** Deploy endpoints queue the work and return `deployment_uuid`
   right away ([DeployController.php#L540-L636](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DeployController.php#L540-L636));
   the status comes from `GET /deployments/{uuid}`
   ([#L132](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DeployController.php#L132)).
   A successful apply does not mean the app is running. Do not deploy from Create unless
   the user asks for it (e.g. an explicit attribute), and poll with a timeout if you wait.
10. **Errors.** Missing token: 401 `"Unauthenticated."`; token of another team: 400
    `"Invalid token."` ([api.php#L41-L44](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/api.php#L41-L44));
    missing ability: 403 `"Missing required permissions: <ability>"`. Every `DELETE` needs the
    `delete` ability (since v4.6.0; on v4.5 every `DELETE` needs `write`, and deleting an
    application, database or service also `deploy`), create and update need `write`,
    reads need `read`; `root` allows all. A token limited to some projects gets 403 on routes
    outside them. API disabled or IP not allowed: 403
    ([ApiAbility.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Middleware/ApiAbility.php),
    [ApiAllowed.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Middleware/ApiAllowed.php),
    [ApiIpAllowed.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Middleware/ApiIpAllowed.php)).
    Show the API message to the user verbatim (`APIError.Error()` does).
11. **Rate limits.** 200 requests per minute per token (`API_RATE_LIMIT`), then 429 with
    `Retry-After` ([Kernel.php#L96](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Kernel.php#L96)).
    Too many 401/403 answers block the token for 1, 5, then 15 minutes
    ([ThrottleFailedApiRequests.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Middleware/ThrottleFailedApiRequests.php)).
    The client sends a request again (5 tries) after `Retry-After`, but at least 1, 2, 4, 8
    seconds: at the end of a window Coolify sends `Retry-After: 0` and an at-once retry gets 429
    again. A `Retry-After` over 60 seconds is returned as an error. The acceptance suite sends
    more than 200 requests per minute, so CI sets `API_RATE_LIMIT=2000` and
    `API_FAILED_REQUEST_RATE_LIMIT=1000` (`coolify-up.sh`); with the defaults the retries make a
    run slower. A 404 of the web routes is JSON too, so the client refuses an endpoint
    without `/api/v1` and never follows redirects. `client.IsNotFound` (404 = deleted) is true
    only for Coolify's own answer, a JSON `message` such as "Project not found.": not for a
    proxy's HTML page or Laravel's "The route ... could not be found." (a Coolify without the
    route). The client reads at most 32 MiB of an answer.
12. **The spec is not exact.** It references `#/components/responses/403` without defining
    it, most fields are optional and untyped beyond `string`, and response schemas list
    fewer fields than the API returns. Trust the controller.
13. **Versions.** The provider supports Coolify v4.5.1 (`client.MinimumVersion`) to the newest
    release (`client.TestedVersion`, the tag of `api/README.md`; a test keeps them equal). See
    "Coolify versions" below.

### Coolify versions

Decided 2026-12-01: the minimum is v4.5 (from v4.5.1: an env var update on v4.5.0
clears the value when the request has none), CI tests the newest patch of each minor version.
Facts from the controllers at v4.5.3, v4.6.0 and v4.7.10 are in docs-src/internal/coolify-versions.md.

- Configure reads `GET /version` once (plain text, `read` ability, cached in the client) and
  refuses a Coolify older than `client.MinimumVersion`. A version it cannot read is not checked.
- An item that a later Coolify added calls `common.RequireVersion` in Configure: Terraform stops
  at plan time with "coolify_x needs Coolify vX or newer; the instance runs vY" instead of a 404
  at apply. An attribute calls `common.RequireAttributeVersions` in ModifyPlan with a
  `VersionedAttribute` (`Needs` for only some values, e.g. `delete_backups = true`).
- Requests must work on every supported version: do not send a field that an older Coolify
  refuses ("This field is not allowed.") unless the user set it (then it is gated), and read
  answer fields that an older Coolify lacks as pointers (null, not `false`).
- Tests: the emulator answers the routes of `TestedVersion`; `SetVersion` changes only its
  `GET /version`, for the plan-time checks. Acceptance tests of a newer item call
  `acctest.SkipBelow(t, "4.x.0")`.
- S3 storages before v4.7: only s3; create and update refuse `type`, `skip_tls_verification`
  and `private_key_uuid` with 422 ([S3StoragesController.php#L264](https://github.com/coollabsio/coolify/blob/v4.5.3/app/Http/Controllers/Api/S3StoragesController.php#L264)),
  and GET has none of them. v4.7.10 defaults `type` to s3 and `skip_tls_verification` to false,
  so the provider sends them only when they differ; a missing `type` reads as s3.
- Deploy before v4.7: a skipped application deploy ("Deployment already queued for this
  commit.") answers a new `deployment_uuid` that Coolify never saves
  ([DeployController.php#L517](https://github.com/coollabsio/coolify/blob/v4.5.3/app/Http/Controllers/Api/DeployController.php#L517)),
  so `coolify_deploy` warns and does not wait for it. Only v4.7 pulls the latest images of a
  service on deploy.
- An action that needs a newer Coolify sets `minimum` on its `simpleAction`.
- Settings: `SettingsField.Minimum` (common settings: team, notifications, instance email) and
  `settingKind.minimum` / `settingField.minimum` (server settings) gate a field or a whole
  resource and add "Needs Coolify vX or newer." to its description. Before v4.7 the instance
  email settings drop unknown fields without an error, so the gate is the only protection.
- Scheduled tasks before v4.7 have no `use_shell` (the job always runs `sh -c`): the provider
  leaves it out and stores `true` when the answer has none; only `use_shell = false` is gated.
- Answer fields that an older Coolify lacks are pointers (`client.Team.ScanImagesOnNewServers`,
  `client.ScheduledTask.UseShell`), so a data source shows null, not `false`.

## Before you commit

```shell
go build ./...
go vet ./...
gofmt -l .            # must print nothing
make lint             # golangci-lint
go test ./... -count=1 -timeout=15m
go generate ./...     # then git status must show no changes in docs/ or examples/
for m in . tools tools/golangci-lint tools/govulncheck; do (cd $m && go mod tidy -diff); done
go tool -modfile=tools/govulncheck/go.mod govulncheck ./...
shellcheck --severity=style .github/scripts/*.sh scripts/*.sh   # only when a script changed
jactionlint           # only when .github/ changed (profile in .github/jactionlint.yaml)
```

CI runs all of them. Install jactionlint from
[github.com/jdx/jactionlint](https://github.com/jdx/jactionlint) and shellcheck from your package
manager (CI uses `koalaman/shellcheck` v0.11.0).

## CI and releases

`.github/workflows/ci.yaml` runs every check above on each push to `main` or a version branch,
the emulator tests on Terraform 1.14 to 1.17 and OpenTofu 1.13, and the acceptance tests against a throwaway
Coolify that the job starts on its own runner (`.github/scripts/coolify-up.sh`: files from the
release's commit, a token with `read`, `write` and `delete`; on v4.5 `read`, `write`, `deploy`
and `COOLIFY_TEST_DEPLOY=1`), once for each supported Coolify minor version (the matrix in
`ci.yaml`: the newest patch and its full commit) and each group of packages
(`.github/scripts/acceptance-packages.sh`; a new package goes into the group `rest` by itself).
The `full` groups have a token with every permission (`COOLIFY_TEST_DEPLOY`, `_READ_SENSITIVE`,
`_WRITE_SENSITIVE`, `_PROOFS` set) and run only the tests that call `acctest.Privileged(t)`
before `tfresource.Test` (`COOLIFY_TEST_PRIVILEGED=only`); the other groups skip those tests
(`=skip`), so each test runs once per Coolify version. `full` runs every package except
`cloudserver`; `full-cloud-hetzner` (Hetzner and Hostinger), `full-cloud-digitalocean` and
`full-cloud-vultr` (every other cloud, so a new cloud is never left out) split `cloudserver`,
because each cloud server test waits about 30 s for a server validation
(`.github/scripts/run-acceptance.sh` picks the tests). A test that needs
more than the documented token (read, write, delete) calls `acctest.Privileged` (the deploy,
sensitive, proof and cloud server helpers do it); a test step that proves a refusal without
`deploy` takes `SkipFunc: acctest.WithDeploy` and stays a normal test.
Tests that need an outside service get it on the runner: `.github/scripts/ci-services.sh
<service>...` (after `coolify-up.sh`; images pinned by digest, credentials made fresh, output
`KEY=value` for `$GITHUB_ENV`, secrets masked in the workflow step). Group `apps`: `gitea` (a
private repository in Gitea and a Gitea app in Coolify written with tinker, because the API cannot
create one) and `openbao` (Vault-compatible, its host in the instance setting
`webhook_allowed_internal_hosts`, because Coolify's Vault client refuses private addresses
otherwise). Group `full`: `registry` (registry:3 with htpasswd at `localhost:5000`). A new
outside service goes into this script, not into a secret.
Coolify calls fake cloud and Cloudflare APIs (`internal/fakeapis`) in every acceptance job:
`coolify-up.sh` runs `.github/scripts/fake-apis.sh start` before `docker compose up` and
`configure` after the token is made. The fake runs on the `coolify` network; compose
`extra_hosts` maps `api.hetzner.cloud`, `api.digitalocean.com`, `api.vultr.com`,
`developers.hostinger.com` and `api.cloudflare.com` to it, and a CA made in the job is trusted
only by the throwaway Coolify (the runner's bundle plus that CA, mounted read-only over
`/etc/ssl/certs/ca-certificates.crt`). Tokens are fixed and not secret (`fake-cloud-token`,
`fake-cloudflare-token`, zone `example.com`). In the `full` groups the fake has a pool of 10 real servers
(Coolify's `docker/testing-host` image at the release commit: sshd and the Docker CLI on the
runner's Docker): a machine that a test buys becomes a free pool server with the SSH keys that
Coolify sent, so Coolify validates it over SSH. The step "Check the fake clouds" fails when a
Hetzner, DigitalOcean or Vultr machine is left after the tests. Tests that check what Coolify
sent to a cloud read the fake's `GET /state` at `COOLIFY_TEST_FAKE_APIS_URL`; tests that write to
OpenBao themselves use `COOLIFY_TEST_SECRET_MANAGER_API_URL` (the runner's published port). The `migration` job runs the end-to-end
migration test in a job of its own (it runs a third-party provider). No test job uses a secret,
so pull requests from forks get the same checks. A new Coolify version: new `api/openapi.json`
and table, and a new line in the matrix.
The `fuzz` job fuzzes every target for 30 s, and the workflows job runs jactionlint and
shellcheck (`koalaman/shellcheck`, pinned by digest) on `.github/scripts/`. The `release-build`
job runs the GoReleaser of `release.yaml` with `--snapshot` (nothing is published), signs with a
throwaway GPG key, and checks the files that the Terraform Registry reads
(`.github/scripts/check-release-files.sh`), so a broken release configuration fails before a tag.
The group `services` also runs with OpenTofu against Coolify v4.7.10 (OpenTofu has no `action`
blocks, so the action tests skip there).
`release.yaml` runs on a version tag: the tests, then GoReleaser with GPG signing and build
provenance attestations. Rules for every workflow change (`jactionlint` enforces most):

- `permissions: {}` at the top; each job gets only what it needs, with a comment for each
  write permission. `cache-mode: none` (no cache poisoning), `persist-credentials: false`,
  a `timeout-minutes` and a fixed runner label (`ubuntu-26.04`, never `-latest`).
- Pass `${{ }}` values to scripts through `env:`, never inside `run:`.
- Actions are locked in `.github/workflows/actions.lock`. After changing a `uses:`, run
  `gh actions-lock` (extension `github/gh-actions-lock`) and commit the lockfile. Never edit
  it by hand. Tools take exact versions (Terraform, GoReleaser).
- The only secrets are in the `release` environment (`GPG_PRIVATE_KEY`, `PASSPHRASE`);
  restrict it to version tags and require a reviewer.

Release: `scripts/release.sh X.Y.Z` writes the change files (`.changes/`) into a dated section
of `CHANGELOG.md`, makes a signed commit and tag, and asks to push them
([docs-src/internal/releasing.md](docs-src/internal/releasing.md)). The workflow refuses tags
that are not release versions or not on `main` (a pre-release may be on a version branch),
and on `main` tags without a dated changelog section. It reuses the CI run of the commit on its
branch and publishes the changelog section as the release text (for a pre-release of a version
branch: the change files of the branch).

## Check your work with the devkit

The devkit is the team's web UI and command line for the provider against a real Coolify. It is
optional: `go test` and CI run every check. It becomes open source as
`github.com/coollabsio/coolify-terraform-devkit`; clone it next to this repository:
`git clone https://github.com/coollabsio/coolify-terraform-devkit ../terraform-devkit`. It expects
this repository at `../terraform-provider-coolify` or `../coolify-terraform` (else set `DEVKIT_PROVIDER_REPO` in its `.env`). Setup
(Node, aube, an instance and its token in `.env`) is in the devkit's README.
The command line runs the same checks as its UI. Run it from the devkit folder; `--json` prints one JSON document (progress goes to stderr). Exit code:
0 ok, 1 a check or run failed, 2 wrong use. Tokens never leave the devkit: acceptance tests and
Terraform runs go through its recording proxy.

```shell
cd ../terraform-devkit
aube run devkit doctor --json                     # go, terraform, this repo, build, instance
aube run devkit build                             # go install into the devkit (dev_overrides)
aube run devkit resource coolify_<name> --json    # contract checks and field gaps
aube run devkit test --resource coolify_<name> --suite all   # emulator + acceptance
aube run devkit scenario <scenario> apply --json  # Terraform apply + the scenario checks
aube run devkit scenario <scenario> destroy
aube run devkit cleanup                           # tfacc- leftovers on the instance
aube run devkit runs                              # recorded runs (newest first)
aube run devkit run <run id>                      # each rejected request: body, answer, cause
aube run devkit missing                           # API objects the provider lacks (Terraform resources)
aube run devkit versions                          # Coolify version of this provider vs the newest release
aube run devkit spec-diff                         # API changes from api/openapi.json's version to the newest
```
