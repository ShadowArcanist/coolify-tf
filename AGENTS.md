# AGENTS.md

Rules for AI agents (and humans) who write code in this repository: the official
Terraform provider for [Coolify](https://coolify.io).

What to build next, in which order, and what each part must handle:
[`todo/README.md`](todo/README.md). Update it when you finish an item.

## Ground rules

- Source of truth is the Coolify API at the tag in [`api/README.md`](api/README.md)
  (now `v4.7.10`): the spec [`api/openapi.json`](api/openapi.json) and, when the spec is
  unclear or wrong, the Coolify source at that tag
  (`routes/api.php`, `app/Http/Controllers/Api/*.php`, `app/Models/*.php`,
  `bootstrap/helpers/api.php`, `app/Support/ValidationPatterns.php`).
  Read the controller before you model a resource. Link the lines you relied on in your PR.
- Never copy code from community Coolify providers. Write it fresh.
- Never put secrets in the repository: no tokens, no `.env`, no Terraform state.
  The provider reads secrets only from its configuration or the environment.
- Keep it simple: hand-written resources, plain Go, no code generators, no helper
  layers "for later". Copy the shape of `coolify_project` for a new resource.
- Commits: one-line conventional subject with a scope, `type(scope): summary`
  (`feat(server): add the coolify_server resource`), no body, no trailers. Scope: the resource
  without `coolify_` in kebab case (`project`, `private-key`, `project-environment`, `server`,
  `server-destination`) or the area (`client`, `provider`, `data-sources`, `emulator`, `api`, `acceptance`,
  `workflows`, `agents`, `todo`, `readme`, `changelog`, `deps`, `tools`, `repo`). Every commit
  must pass `go build ./...`.

## Stack

| What | Version | Where |
|---|---|---|
| Go | 1.26 (`go.mod`) | `toolchain` in `go.mod` names the newest 1.26 patch: CI and releases build with it (security fixes); raise it when govulncheck reports the standard library |
| terraform-plugin-framework | v1.19 | provider, resources |
| terraform-plugin-framework-validators | v0.19 | plan-time validation |
| terraform-plugin-testing | v1.16 | acceptance and emulator tests |
| tfplugindocs | v0.25 | `docs/`, pinned in `tools/go.mod` (Go `tool` directive) |
| golangci-lint | v2.15 | pinned in `tools/golangci-lint/go.mod` (own module, as upstream recommends) |
| govulncheck | v1.10 | pinned in `tools/govulncheck/go.mod` (own module) |
| Terraform CLI | >= 1.14 for users: CI tests the newest patch of 1.14 to 1.17 and OpenTofu 1.13 (`.github/workflows/ci.yaml`); keep this, the README and the test matrix in step | tests use the `terraform` on `PATH` (`TF_ACC_TERRAFORM_PATH` for OpenTofu) |

## Layout

```
main.go                      provider server + go:generate directives (docs)
api/openapi.json             Coolify OpenAPI spec, unchanged copy (see api/README.md)
internal/client/             hand-written typed API client
  client.go                  Config, New, do(): auth, JSON, User-Agent, X-Devkit-Run
  errors.go                  APIError (status + message + field errors), IsNotFound
  projects.go                one file per API area: types + methods (private_keys.go, ...)
internal/provider/           provider schema, Configure (endpoint, token, version check), the list of
                             resources and data sources
internal/<domain>/           one package per API area: project, privatekey, server, application,
                             database, service, env, tag (new areas get a new package)
  <name>_resource.go         one file per resource
  <name>_data_source.go      one file per data source (lookups by uuid or name)
  *_test.go                  package <domain>_test: test cases, run against real Coolify and the emulator
  export_test.go             only when the tests need an unexported name: a small test view of it
  doc.go                     package comment
internal/common/             shared by several domains: validators (Coolify's rules), placement,
                             limits, the tags set, value helpers (Known*Pointer, Values, NullValue)
internal/acctest/            shared test helpers: ProviderFactories, PreCheck, Client, ErrorText,
                             CheckRequiresReplace, emulator setups, configs that other domains build on
internal/emulator/           Coolify emulator: in-memory Coolify API for tests (httptest); emulator.go
                             has routing and shared checks, one file per API area
examples/                    examples used by the docs
docs/                        generated, do not edit by hand
tools/                       pinned tools (tfplugindocs, golangci-lint)
```

## Provider configuration

| Attribute | Env | Notes |
|---|---|---|
| `endpoint` | `COOLIFY_ENDPOINT` | Full base URL ending with `/api/v1` (checked). Config wins over env. `http` off this machine is refused unless `allow_insecure`. |
| `token` | `COOLIFY_TOKEN` | Sensitive. Prefer the env var. |
| `allow_insecure` | `COOLIFY_ALLOW_INSECURE` | Bool. Allows `http` to another machine; config wins over env. |
| | `DEVKIT_RUN` | Optional. Sent as `X-Devkit-Run` header so the devkit can group recorded calls. |

The client sends `Authorization: Bearer <token>`, `Accept: application/json`,
`Content-Type: application/json` (with a body) and
`User-Agent: terraform-provider-coolify/<version>`.

## How to add a resource

1. Read the controller methods for create, get, update and delete at the pinned tag.
   Write down: the `$allowedFields` of create and update, the validation rules,
   what create returns, what GET returns (and what it hides), status codes.
2. Client (`internal/client/<area>.go`):
   - a response struct with only the fields the provider uses,
   - a `Create…Request` and `Update…Request` struct with **exactly** the fields that
     endpoint accepts (they differ: e.g. create often takes `project_uuid`, update does not),
   - methods that call `c.do(...)`.
   - Add the operation ids to `TestRequestsMatchSpec` in `internal/client/client_test.go`.
     If the spec is wrong and the controller accepts a field the spec lacks, say so in the
     PR and handle it explicitly in the test.
3. Resource (`internal/<domain>/<name>_resource.go`, a new package for a new API area), copy
   `internal/project/project_resource.go`. Shared parts come from `internal/common`; a test
   that needs another domain's config uses `internal/acctest` (put it there if it is missing).
   - `uuid`: Computed + `UseStateForUnknown()`.
   - Fields the API cannot change after create: `RequiresReplace()`.
   - Secrets: `Sensitive: true`.
   - Create: POST, then save the plan with the new uuid in the state **before** the GET, then
     GET by uuid and set state from the GET (create returns only `{uuid}`). If the GET fails,
     Terraform keeps the resource (tainted) instead of leaving it in Coolify unknown.
     Test it like `TestProject_readBackFails`.
   - Read: GET; `client.IsNotFound(err)` means `resp.State.RemoveResource(ctx)`.
   - Update: PATCH with only update-allowed fields, then GET.
   - Delete: DELETE; treat 404 as success.
   - Import: `ImportStatePassthroughID` on `uuid`.
   - Normalise what Coolify normalises (see quirks), so the second plan is empty.
4. Register it in `CoolifyProvider.Resources` (`internal/provider/provider.go`).
5. Coolify emulator: add the endpoints to `internal/emulator/` (a new `<area>.go` and a route in
   `emulator.go`), copying the controller (allowed fields, validation messages, status codes,
   answer shapes).
6. Tests (`<name>_resource_test.go`, `package <domain>_test`), see below.
7. Example `examples/resources/coolify_<name>/resource.tf`, `import.sh` and `import-by-string-id.tf`
   (an `import` block), then `go generate ./...`.
8. Run the checks in "Before you commit".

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
  go test ./... -count=1                                   # unit + emulator tests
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
  password, and closes the port with `is_public = false`).
- They run only with `COOLIFY_TEST_PROOFS=1` (`acctest.RequireProofs`): every permission,
  Coolify's localhost server is the test machine (ports at the endpoint's host,
  `acctest.ServerHost`) and `docker` works for the test user. CI sets it in the group `full`.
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
- Tests that set `requestTimeout`, `maxResponseSize` or `retryBackoff` put them back in
  `t.Cleanup` and must not use `t.Parallel`.
- `internal/client/tls_test.go` makes a private CA with Go's crypto: a server with its
  certificate is refused; on Linux a copy of the test binary trusts it through `SSL_CERT_FILE`.
  The provider never skips TLS verification: `allow_insecure` only allows `http`.

### Random and fuzz tests

- `Test<Name>_random` / `TestAcc<Name>_random` (`random_test.go` in project, tag, privatekey,
  env, application, scheduledtask, server) send `acctest.StrangeTexts`, length edges and random
  texts (`acctest.RandomText`) through `acctest.RandomSteps`. A text that the attribute's
  validators accept must apply, give an empty plan and come back unchanged in the state and
  from the API; a text that they refuse must fail at plan time. Emulator: all strange texts and
  20 random ones; real Coolify: 8 strange and 3 random. `COOLIFY_TEST_RANDOM=<n>` sets the
  random count (and uses all strange texts). A new free-text attribute gets a field there.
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
   returns before you compare it with state. Not verified against a real instance yet.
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
    again. A `Retry-After` over 60 seconds is returned as an error. The acceptance suite passes
    200 requests per minute, so CI depends on this. A 404 of the web routes is JSON too, so the client refuses an endpoint
    without `/api/v1` and never follows redirects. `client.IsNotFound` (404 = deleted) is true
    only for Coolify's own answer, a JSON `message` such as "Project not found.": not for a
    proxy's HTML page or Laravel's "The route ... could not be found." (a Coolify without the
    route). The client reads at most 32 MiB of an answer.
13. **Versions.** The provider supports Coolify v4.5.1 (`client.MinimumVersion`) to the newest
    release (`client.TestedVersion`, the tag of `api/README.md`; a test keeps them equal). See
    "Coolify versions" below.
12. **The spec is not exact.** It references `#/components/responses/403` without defining
    it, most fields are optional and untyped beyond `string`, and response schemas list
    fewer fields than the API returns. Trust the controller.

### Coolify versions

Decided with the user 2026-12-01: the minimum is v4.5 (from v4.5.1: an env var update on v4.5.0
clears the value when the request has none), CI tests the newest patch of each minor version.
Facts from the controllers at v4.5.3, v4.6.0 and v4.7.10 are in todo/14-coolify-versions.md.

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

### Projects

- Create and update accept only `name` and `description`
  ([ProjectController.php#L242](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L242),
  [#L356](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L356)).
  Update touches only the keys sent (`$request->only(...)`), `description: null` clears it.
- `name`: required on create, 3-255 characters, `ValidationPatterns::NAME_PATTERN`;
  `description`: nullable, max 255, `DESCRIPTION_PATTERN`
  ([ValidationPatterns.php#L15-L20](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L15-L20),
  [#L510-L546](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L510-L546)).
- Every new project gets a `production` environment
  ([Project.php#L64-L76](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Project.php#L64-L76));
  GET returns it under `environments`
  ([ProjectController.php#L103](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L103)).
  The provider models them as `coolify_project_environment`.
- Delete needs the `delete` ability
  ([routes/api.php#L125](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L125)).
  It answers 400 "Project has resources, so it cannot be deleted." while applications,
  databases or services exist
  ([ProjectController.php#L474-L476](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L474-L476),
  [Project.php#L163](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Project.php#L163)).

### Project environments

- Routes: `POST /projects/{uuid}/environments` (`write`), `GET /projects/{uuid}/{env}` (`read`,
  without `/environments`!), `PATCH`/`DELETE /projects/{uuid}/environments/{env}`
  (`write`/`delete`) ([routes/api.php#L108-L121](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L108-L121)).
  `{env}` is a name or a uuid, and the name is tried first: always send the uuid.
- Create accepts only `name` ([ProjectController.php#L609](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L609));
  the provider sets the description with a PATCH after the POST. Update accepts `name` and
  `description` and answers 200 ([#L738](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L738)).
- Coolify stores the name in lower case with `-` for `/`
  ([Environment.php#L182-L185](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Environment.php#L182-L185)),
  so the provider refuses other names at plan time.
- 409 "Environment with this name already exists." (also for `production`, which every
  project has). The check compares the name as sent, before the lower-casing.
- GET loads every application, database and service of the environment
  ([#L146](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L146));
  the client decodes only `uuid`, `name`, `description`. The project is in the answer only as
  a numeric id, so `project_uuid` comes from the state.
- Delete answers 400 "Environment has resources, so it cannot be deleted." while any
  application, database or service is in it, and deletes its shared variables
  ([Environment.php#L50-L95](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Environment.php#L50-L95)).

### Private keys

- Routes: `POST /security/keys` (`write`), `GET`/`PATCH /security/keys/{uuid}` (`read`/`write`),
  `DELETE` (`delete`)
  ([routes/api.php#L127-L132](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L127-L132)).
- Create: `name` 3-255 characters (a sent `null` fails, a missing name gets a random one),
  `description` like projects (missing: "Created by Coolify via API"), `private_key` required
  ([SecurityController.php#L191-L210](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L191-L210)).
  Create has no allowed-fields check. A key that does not start with `-----BEGIN` is
  base64-decoded ([#L212-L217](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L212-L217)).
- Invalid keys answer 422 with only a `message`: not loadable, not OpenSSH/PEM (PuTTY), DSA,
  RSA under 2048 bits ([PrivateKey.php#L155-L186](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L155-L186)).
  A key that the team already has: 422 "Private key already exists." on create
  ([SecurityController.php#L224-L230](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L224-L230)),
  "This private key already exists." (with `errors.private_key`) on update and on two parallel
  creates, which both pass the controller's check
  ([PrivateKey.php#L68-L88](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L68-L88)).
- Update accepts only `name`, `description`, `private_key` and touches only the keys sent; a
  new key keeps the uuid, so servers that use it keep it
  ([SecurityController.php#L314-L352](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L314-L352)).
- Coolify stores the key trimmed with one final newline (`formatPrivateKey`) and returns it
  only to tokens with `read:sensitive`
  ([SecurityController.php#L15-L28](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L15-L28)),
  so the provider never reads `private_key` back. It offers `private_key_wo` (write-only, never
  in the state) with `private_key_wo_version`; a changed fingerprint clears `private_key` and the
  version in the state, so the next apply sends the key again. Every new secret attribute gets
  the same pair (`<name>_wo`, `<name>_wo_version`). GET adds `public_key` (OpenSSH with an empty
  comment, so a trailing space; the provider trims it) and `fingerprint` (sha256, base64
  without padding, the same as `ssh.FingerprintSHA256` without `SHA256:`)
  ([PrivateKey.php#L235-L244](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L235-L244),
  [#L415-L425](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L415-L425)).
- Delete answers 422 "Private Key is in use and cannot be deleted." while a server, an
  application, a git app or an S3 storage uses the key
  ([SecurityController.php#L443-L448](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L443-L448),
  [PrivateKey.php#L394-L402](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L394-L402)).

### Servers

- Routes: `POST /servers`, `GET`/`PATCH`/`DELETE /servers/{uuid}`
  ([routes/api.php#L168-L206](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L168-L206)),
  [ServersController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php):
  create [#L545](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L545),
  get [#L217](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L217),
  update [#L767](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L767),
  delete [#L1044](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1044).
- Create defaults: random name, user `root`, port 22, proxy `TRAEFIK`, role `both`. The update
  endpoint has many more fields (`concurrent_builds`, `wildcard_domain`, ...) that create does
  not accept; the resource does not manage them yet.
- The model rewrites values on save ([Server.php#L2042-L2098](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Server.php#L2042-L2098)):
  `ip` loses unsafe characters and IPv6 gets its short lower-case form, `user` loses characters
  outside `[A-Za-z0-9._-]`. The provider refuses such values at plan time.
- GET returns the private key only as `private_key_id` (an integer), so `private_key_uuid` comes
  from the state. `proxy.type` and `settings.server_role`, `is_reachable`, `is_usable` are nested.
- 400 "A server with this IP/Domain and SSH port is already in use." (any team).
- Changing the proxy type needs the `deploy` permission (403 "Missing required permissions:
  deploy. ..."); setting it on create does not.
- `instant_validate` starts `ValidateServer` in the background; create and update answer before
  it ends. `is_reachable`/`is_usable` show the result on a later GET.
- Delete: 400 while the server has resources (unless `force`, which needs `deploy`) and always
  for the localhost server (id 0). The delete job runs `docker rm -f coolify-sentinel` on the server.
- The localhost server (id 0, `host.docker.internal`, user from the key file name) and its
  destination `coolify` are created when Coolify starts, from `/data/coolify/ssh/keys/id.<user>@host.docker.internal`
  ([ProductionSeeder.php#L84-L160](https://github.com/coollabsio/coolify/blob/v4.7.10/database/seeders/ProductionSeeder.php#L84-L160)).
  Coolify then keeps the key in its database and removes that file.
  CI's `coolify-up.sh` makes that key and lets it log in on the runner, plus a second key for
  `coolify_server` tests (`COOLIFY_TEST_SSH_HOST`, `COOLIFY_TEST_SSH_KEY`). Tests that need a
  validated server use the localhost server (`testLocalhostServerUUID`).

### Destinations

- Routes: `POST /servers/{server_uuid}/destinations`, `GET`/`PATCH`/`DELETE /destinations/{uuid}`
  ([routes/api.php#L198-L203](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L198-L203),
  [DestinationsController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php)).
  Create and update answer with the whole destination (`uuid, name, network, type,
  server_uuid`), so the provider needs no read-back. A missing destination or server is a 404
  from `firstOrFail()` ("No query results for model ...").
- Create: `network` required (`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`, max 255; `bridge`, `host`, `none`
  refused), `name` defaults to `<server name>-<network>`, `type` must match the server. Only
  `name` can be updated.
- Create does not make the Docker network (the first deployment does), but checks over SSH that
  it does not exist: 400 "Server is not functional." until the server is validated, 422 when the
  network exists (every validated server has `coolify`), 409 for the same network twice.
  A new `coolify_server` with `instant_validate` and its destination in one apply fail with the
  400, because the validation runs in the background.
- Delete: 409 "Destination has attached resources, detach first."; otherwise it runs
  `docker network rm` on the server (a missing network is ignored) and answers 200 "Deleted.".

### Applications

- **Placement**: `project_uuid` + `environment_name` or `environment_uuid` (one is required,
  422), `server_uuid`, `destination_uuid`. The destination is used **only when the server has
  more than one**; with one it is ignored. A build-only server cannot host (422). GET returns
  only `environment_id` and `destination_id` (integers): the uuids come from the state.
- **Name**: optional; missing gives `docker-image-<id>` or a name from the repository.
- **Domains** (`domains` in, `fqdn` out): `ValidationPatterns::normalizeApplicationDomains`
  on create, then `DomainPortOverrides::normalize` in the model's saving hook
  ([Application.php#L353-L438](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Application.php#L353-L438)).
  Without domains, `autogenerate_domain` (default true) sets an sslip.io-style URL after the
  create. So `domains` is Optional + Computed, and the provider refuses forms that change
  (upper case, a port, duplicates) at plan time.
- **Docker image** ([#L2653](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L2653)):
  required `docker_registry_image_name` (`DockerImageFormat`, max 255); the name and tag go
  through `DockerImageParser`: a missing tag becomes `latest`, a digest gets `@sha256` on the
  name. `ports_exposes` matches `^(\d+)(,\d+)*$`. Coolify sets `git_repository =
  coollabsio/coolify`, `git_branch = main` on image apps: do not expose them for this source.
- **Public git** ([#L1791](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1793)):
  required `git_repository` (`ValidGitRepositoryUrl`), `git_branch`, `build_pack`
  (`BuildPackTypes`: nixpacks, static, dockerfile, dockercompose, ...). Rewrites: an SSH URL
  becomes https; on create a `github.com` URL is stored as `owner/repo` (update stores the URL as sent, CI 2026-11-30). Compare the normalized form,
  or the plan never settles. `dockercompose` refuses `domains` (uses `docker_compose_domains`).
- **Model mutators**: `base_directory` gets a leading `/`, `publish_directory` too (or null),
  `ports_mappings` `""` becomes null; the saving hook trims `install/build/start_command`,
  `base_directory`, `publish_directory`, `git_repository`, `git_branch`, `git_commit_sha`.
- **Hidden without `read:sensitive`** (`Application::COMMAND_AND_CONFIGURATION_ATTRIBUTES`,
  [Application.php#L277-L289](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Application.php#L277-L289)):
  `install_command`, `build_command`, `start_command`, `pre/post_deployment_command`,
  `health_check_command`, `health_check_response_text`, `custom_docker_run_options`,
  `docker_compose_custom_*_command`, `custom_nginx_configuration`; also `http_basic_auth_password`,
  `git_https_password`, `manual_webhook_secret_*`. The provider cannot read these back with a
  normal token: keep them from the state (like `private_key`), never compare them on Read.
- The model fills `manual_webhook_secret_*` with random values on create.
- Create answers 201 `{uuid, domains}`; read the rest with GET.
- **Dockerfile** ([#L2517](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L2517)):
  `dockerfile` base64; create takes `ports_exposes` from the first `EXPOSE` (80 without one) and
  ignores the request's, so the provider sends a configured port again right after the create.
  Update accepts `dockerfile` only for apps made from a Dockerfile and reads `HEALTHCHECK` again.
  GET hides `dockerfile` (Application `$hidden`).
- **Deploy key** ([#L2283](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L2283)):
  `private_key_uuid` required (404 "Private Key not found."); the repository is not rewritten;
  update has no `private_key_uuid`, so a new key replaces the app; GET hides `private_key_id`.
  A key that an application uses cannot be deleted (422).
- GET cannot tell the git sources apart (public, deploy key, Dockerfile apps all have a
  `build_pack` and a `git_repository`), so the source comes from the state. After an import only
  `docker_image` is filled; the configured block is not a source change (`sourceChanges`).
  `destination_uuid` is not returned either: it replaces only when the state has one.
- `coolify_application` keeps the placement (project, environment, server, destination) from
  the state, compares `git_public.repository` in Coolify's stored form
  (`normalizedGitRepository`), and refuses domains that Coolify would rewrite.

### Applications: the whole API (2026-12-01)

- About 70 flat attributes come from one table (`internal/application/application_fields.go`).
  Visible fields are Optional + Computed; fields GET hides (install/build/start, pre/post
  deployment commands, `custom_docker_run_options`, `custom_nginx_configuration`, `custom_labels`,
  health check command/response text) are Optional only and come from the state; secrets
  (`http_basic_auth_password`, the manual webhook secrets, `git_https_password`) have `_wo` pairs.
  One `$allowedFields` serves all 6 create variants ([#L1617](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1617)); update drops only the
  placement, `type`, `private_key_uuid`, `docker_compose_raw`, `autogenerate_domain`, `tags`
  ([#L3668](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L3668)).
- Sources `github_app {}` and `gitea_app {}`: create calls GitHub/Gitea (tests skip without
  `COOLIFY_TEST_GITHUB_APP`/`_REPOSITORY`, `COOLIFY_TEST_GITEA_APP`/`_REPOSITORY`); the repository is
  stored as `owner/name`; GET returns only a numeric `source_id`, so the app uuid comes from state.
- Domain ports go to `domain_port_overrides`, which GET never returns (not even with
  `read:sensitive`); Coolify keeps an old port when the domain comes again without one, so the
  provider sends `domains: ""` first to remove a port. `is_static` sets `ports_exposes` to 80.
- A new `project_uuid`/`environment_uuid` uses `POST /applications/{uuid}/move` (the uuid stays;
  move accepts any environment of the team, so the provider checks the project first). `/migrate`
  answers 404 outside dev: a server change stays a replace.
- Destroy options are query options of DELETE: the provider defaults `delete_volumes` to **false**
  (Coolify: true), so a destroy or a replace never deletes data; the rest keep Coolify's
  defaults.
- `docker_compose_domains` (`application_compose.go`): create stores it without a compose file and
  queues `LoadComposeFile`, which clones the repository and writes `docker_compose_raw`; until
  then an update answers 422 "Cannot set docker_compose_domains without docker_compose_raw" (nothing
  saved): the provider retries for up to 60 s ([#L3925-L3933](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L3925)). Update keeps only
  services of the compose file; a missing `redirect` key keeps the old redirect. GET returns it as
  a JSON string without ports. `docker_compose_raw` is not an attribute: the job overwrites it,
  update does not take it, GET hides it. A compose app gets 422 for `domains`.
- Domain conflicts (`checkIfDomainIsAlreadyUsedViaAPI`, [domains.php#L273-L374](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/domains.php#L273)):
  other applications, service applications and the instance fqdn, compared without scheme, port
  and final `/`; 409 "Domain conflicts detected. Use force_domain_override=true to proceed.". For
  `domains` only while the server's proxy runs, for compose domains always. `force_domain_override`
  is never stored; the provider sends it only when true.

### Databases

- Placement as for applications (destination used only with more than one; 422 for a build-only
  server). Missing environment: 422 "You need to provide a valid environment_name or environment_uuid."
- Shared fields: `name`, `description`, `image`, `is_public`, `public_port` (1024-65535, 400 when
  used by another database), `public_port_timeout`, `limits_*`, `instant_deploy` (needs `deploy`), `tags`.
- PostgreSQL ([#L2297](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2297)):
  `postgres_user`, `postgres_db` (identifier, 1-63), `postgres_password` (1-128; default a random
  64-character password), `postgres_initdb_args`, `postgres_host_auth_method`, `postgres_conf`
  (base64). Defaults: image `postgres:18-alpine`, name `postgresql-database-<uuid>`
  ([databases.php#L31](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/databases.php#L31)).
- Redis ([#L2495](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2495)):
  `redis_password`, `redis_conf` (base64). The password is not a column: Coolify keeps it in the
  env var `REDIS_PASSWORD` (and `REDIS_USERNAME=default`)
  ([databases.php#L52](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/databases.php#L52)).
- Hidden without `read:sensitive`: the passwords, `internal_db_url`, `external_db_url`,
  `init_scripts` and `CONFIGURATION_ATTRIBUTES` (`postgres_conf`/`redis_conf`,
  `custom_docker_run_options`). Keep them from the state; offer `<name>_wo` pairs.
- Update ([#L650](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L650)):
  per-type allowed fields plus `health_check_*` (update only). Changing `is_public` needs the
  `deploy` permission (403): it starts or stops a proxy. Create sets it without `deploy`.
- Create answers `{uuid}` (plus the URLs with `read:sensitive`).
- The resources keep the placement, the passwords and the configuration files from the state;
  `is_public` is sent only when it changes.
- One implementation serves all 9 types (`internal/database`): a `databaseKind` lists the
  readable fields, the secrets (each with a write-only pair) and the configuration file of a type;
  `client.DatabaseTypeFields` lists the request fields, checked against the spec. A new type is a
  new `databaseKinds` entry, a constructor, a `dbType` in the tests and the emulator defaults.
- Per type ([#L2297-L2775](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L2297)):
  MySQL and MariaDB have two passwords (root and user); MongoDB's create also takes
  `mongo_initdb_root_password` and `mongo_initdb_database`, which the spec lacks
  (`specMissingFields` in client_test.go); SQLite has no public port and no password, and
  `sqlite_databases` is a comma-separated list of file names. Every password is random (64
  characters) when it is not set ([databases.php](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/databases.php)).

### Databases and services: the whole API (2026-12-01)

- Update-only database fields (`health_check_*`, `redact_all_env_values_in_logs`,
  `include_coolify_default_variables`, `is_log_drain_enabled`) are sent with a PATCH right after
  the create ([DatabasesController.php#L926-L943](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L926)). `redact_*`/`include_*` need
  `manageEnvironment` (team admin); `is_log_drain_enabled = true` answers 422 without a log drain
  on the server. `custom_docker_run_options` cannot be set through the API.
- `internal_db_url`/`external_db_url` and the generated passwords are visible only with
  `read:sensitive` ([#L233-L262](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L233)): Sensitive, null otherwise; with a `_wo` secret the
  state stays null. SQLite has no URLs.
- `POST /databases|services/{uuid}/move` (`environment_uuid` only; any environment of the team)
  replaces the replace for project/environment changes (`common.MovablePlacementAttributes`,
  `common.Move`); the uuid stays.
- Destroy options (`common.DeleteOptionAttributes`) are always sent: `delete_volumes` and
  `delete_backups` default to **false** (Coolify: volumes true), `delete_configurations`,
  `docker_cleanup` true; `delete_connected_networks` (true) only for services and applications
  ([DeleteResourceJob.php#L107](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Jobs/DeleteResourceJob.php#L107)).
- Services: `force_domain_override` is only sent with `urls` (not stored); a domain conflict
  answers 409 with `conflicts[].message` (create rolls back; update keeps the other changes).
  `is_container_label_escape_enabled` and `redact_all_env_values_in_logs` work on create and
  update, `include_coolify_default_variables` on update only ([ServicesController.php#L1260](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1260)).

### Services

- Routes: `POST /services`, `GET`/`PATCH`/`DELETE /services/{uuid}`
  ([ServicesController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php):
  create [#L426](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L426),
  get [#L882](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L882),
  update [#L1232](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1232),
  delete [#L1071](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1071)).
- Create takes `type` (a one-click template; Coolify resolves aliases) or `docker_compose_raw`
  (base64), not both (422). An unknown template: 404 "Invalid service type." with
  `valid_service_types`. The type cannot change later (no update field).
- GET hides `docker_compose_raw` (and `docker_compose`) without `read:sensitive`, returns
  `service_type`, and lists the containers as `applications` (with `fqdn`) and `databases`.
  The provider keeps `type` and `docker_compose` from the state; after an import neither is
  known, and the configured one is not a change of source (`typeChanges`).
- `urls` is a list of `{name, url}` for the containers (applyServiceUrls,
  [#L180](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L180)):
  the same domain normalization as applications, 409 on a domain conflict without
  `force_domain_override`. A container that is not sent keeps its URLs; templates with
  `SERVICE_FQDN_*` get a generated URL.
- `instant_deploy` needs `deploy`. Delete queues `DeleteResourceJob` ("Service deletion request
  queued.") and GET answers 404 at once.

### Environment variables

- One implementation serves all 7 resources (`internal/env`): an `envKind` names the
  parents, the list path, whether the variable is shared (integer `id`) or a resource variable
  (`uuid`), and whether it has the application flags.
- Resource variables (`/applications|databases|services/{uuid}/envs`): create answers `{uuid}`,
  409 when the key exists; update is `PATCH` on the list and finds the variable by `key` (and
  `is_preview` for applications), so a new key means a new variable; delete by uuid. Only
  applications have `is_preview`, `is_runtime`, `is_buildtime`
  ([ApplicationsController.php#L4661](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4661)).
- Shared variables (`/team/envs`, `/projects/{uuid}/envs`,
  `/projects/{uuid}/environments/{env}/envs`, `/servers/{uuid}/envs`): create answers `{id}`;
  update and delete at `.../envs/{id}`; the key can change (409 when taken); a shared variable
  without a value gets 500 (the column is not nullable), so the provider requires `value` or
  `value_wo` for them
  ([SharedEnvironmentVariablesController.php#L167](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SharedEnvironmentVariablesController.php#L167)).
  In `routes/api.php` the `/projects/{uuid}/envs` routes come before `/projects/{uuid}/{env}`.
- No GET of one variable: Read lists and finds the uuid or id. Values are never returned to
  tokens without `read:sensitive` (and never after `is_shown_once`, which cannot be undone), so
  the provider keeps `value` from the state and offers `value_wo`.
- Key: trimmed, `^[A-Za-z_][A-Za-z0-9_.]*$`, max 255. The spec lacks `comment` (and
  `is_runtime`, `is_buildtime` for applications): `specMissingFields`.

### Tags

- `coolify_tag` ([TagsController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/TagsController.php)):
  only `name`; Coolify stores `strtolower(trim(strip_tags(name)))`, 2 to 255 characters, so the
  provider refuses upper case (A-Z only: PHP's `strtolower` changes nothing else) and `<`
  (`common.TagName()`). Create (201) and update answer the tag; 409 when the name is taken. No GET of
  one tag: Read lists `/tags`. Delete removes the tag from all resources.
- The `tags` set of applications, databases and services (`internal/common/tags.go`): create takes
  `tags` in the body (in `Placement`). Create and update only add tags
  ([HandlesTagsApi.php#L130](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/Concerns/HandlesTagsApi.php#L130),
  `syncWithoutDetaching`), so a change goes through `POST /<kind>/{uuid}/tags` (`tag_names`)
  and `DELETE /<kind>/{uuid}/tags/{tag_uuid}`. The GET of the resource does not return tags:
  Read lists `/<kind>/{uuid}/tags`. Coolify creates missing tags and keeps a tag that is removed
  from a resource; the tests delete their tags in CheckDestroy.

### Data sources of applications, databases, services

- `GET /applications`, `GET /databases`, `GET /services` (`read`) return every row, no paging;
  the only filter is `?tag=` on applications. Application list items equal the GET (same
  `removeSensitiveData`). The database list merges all types and adds `backup_configs`; each item
  has `database_type` (`standalone-postgresql`; the data source shows `postgresql`). The service
  list does not load `applications`/`databases`, so a name lookup reads the service again by uuid
  ([ServicesController.php#L297](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L297)).
- `status` is `<state>:<health>` for applications and databases (`exited:unhealthy` when new) and
  an aggregate for services (`exited`). Docker image applications store the placeholders
  `coollabsio/coolify` / `main` as git repository and branch: the data source shows null there.

### S3 storages

- One API for four types: `s3`, `sftp`, `ftps`, `webdav`
  ([BackupStorageType.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Enums/BackupStorageType.php)); allowed fields per type
  ([S3StoragesController.php#L44-L51](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/S3StoragesController.php#L44-L51)).
  `coolify_s3_storage` has a `type` (RequiresReplace: update cannot change it) and copies the
  per-type rules in `ValidateConfig`. Create needs a team admin.
- Create and update do **not** connect to the storage (only `POST .../validate` does, an action),
  but the endpoint goes through `SafeWebhookUrl`: a DNS lookup that refuses private and local
  addresses unless allowlisted ([SafeWebhookUrl.php#L89-L158](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Rules/SafeWebhookUrl.php#L89-L158)).
  So tests use public host names that nobody connects to, and CI needs outbound DNS; a MinIO
  container on a private IP would be refused.
- Create answers 201 `{uuid}`, update 200 `{uuid}` and changes only sent fields; the provider
  sends the endpoint only when it changed. `use_path_style_endpoint` defaults from the endpoint
  (false for aliyuncs.com, myqcloud.com, volces.com, bytepluses.com). Non-S3 types store bucket
  null and region `us-east-1`. `key` and `secret` are hidden without `read:sensitive`: kept from
  state, with `_wo` pairs. A changed sftp host clears the host key and sets `is_usable=false`.
- Delete always answers 200: Coolify moves backup schedules to another storage or turns off
  their S3 upload ([S3Storage.php#L168-L212](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/S3Storage.php#L168-L212)).

### Git apps

- `internal/gitapp`: `coolify_github_app`, `coolify_gitlab_app` and data sources for GitHub,
  GitLab and Gitea apps (Gitea is list-only in the API). Routes `GET/POST /github-apps`,
  `PATCH/DELETE /github-apps/{id}` (same for `/gitlab-apps`), only `GET /gitea-apps`
  ([routes/api.php#L336-L348](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L336-L348)). The id is an **integer**: it is the
  import ID. No GET of one app: Read lists.
- Lists return the team's apps plus system-wide apps of all teams. A fresh Coolify has "Public
  GitHub" and "Public GitLab" (id 0, `is_public`, [ProductionSeeder.php#L63-L83](https://github.com/coollabsio/coolify/blob/v4.7.10/database/seeders/ProductionSeeder.php#L63-L83)):
  Read refuses an `is_public` app, so Terraform never imports and deletes them.
- Secrets are hidden without `read:sensitive` (GitHub `client_secret`, `webhook_secret`; GitLab
  `client_secret`, `webhook_token`); the private key shows only as `private_key_id`. Secrets and
  `private_key_uuid` come from the state, with `_wo` pairs.
- GitHub create requires `webhook_secret` too (the spec does not say so) and answers 201 with the
  app; it never calls GitHub. A missing `api_url` is derived from `html_url`
  ([github.php#L116-L142](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/github.php#L116-L142)); update does the same when
  `html_url` changes without `api_url`. Update uses `$request->only()` (other fields are ignored)
  and answers 200 `{message, data}`. `is_system_wide` needs a root-team admin.
- GitHub delete answers 409 while applications use the app, and its deleting hook **deletes the
  private key** when nothing else uses it ([GithubApp.php#L94-L123](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/GithubApp.php#L94-L123)):
  a replaced or tainted app then fails once with 404 "Private key not found…"; the next apply
  creates the key again.
- GitLab create needs only `name` and `html_url`; trailing `/` is removed from the URLs, `api_url`
  defaults to `<html_url>/api/v4`, a missing `webhook_token` becomes a random one. Update: null
  clears the optional fields.
- URLs go through the DNS check of `SafeWebhookUrl`: GitHub allows private networks on
  self-hosted Coolify (`forGitSource()`), GitLab `html_url`/`api_url` do not.

### Storages

- `internal/storage`: `coolify_{application,database,service}_storage` on one implementation, with
  `type` = `persistent` or `file` like the API. Routes `GET/POST/PATCH /<kind>/{uuid}/storages`,
  `DELETE .../storages/{storage_uuid}` ([routes/api.php#L297-L300](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L297-L300)).
  The list answers `{persistent_storages, file_storages}`; no GET of one storage. Create answers
  201 with the storage; PATCH has no id in the path and finds the storage by `uuid` in the body
  ([ApplicationsController.php#L5749](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5749)). The spec lacks
  `is_host_file` (`specMissingFields`).
- Create stores a persistent volume as `<parent uuid>-<name>`, update stores the name as sent: the
  provider removes the prefix on Read and adds it on update. A relative `fs_path` is resolved in
  the resource directory (`LocalFileVolume::resolveHostPath`); the state keeps the relative form.
- `deploy` is needed for a mount outside the resource directory and for any `content` (Coolify
  writes the file at once, [RequiresDeployForOutsideHostPaths.php#L18-L42](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/Concerns/RequiresDeployForOutsideHostPaths.php#L18)):
  the content tests skip in CI unless `COOLIFY_TEST_DEPLOY=1`. `content` is hidden without
  `read:sensitive`: kept from state, with a `_wo` pair.
- Every persistent volume of a service is read-only (update and delete answer 422): services take
  only `type = "file"`. Delete answers 422 while a backup schedule exists.
- `coolify_<kind>_storage_backup` ([VolumeBackupsController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/VolumeBackupsController.php)):
  `PUT .../storages/{storage_uuid}/backups` creates or replaces and resets every field it is not
  sent, so the provider always sends all fields with Coolify's defaults as schema defaults. There
  is **no API to read a schedule**: Read only checks that parent and storage exist; changes made in
  Coolify do not show, and import is not supported. Only persistent volumes and directories can
  have one; `stop_during_backup` needs `deploy`; DELETE also deletes the archives.

### Cloud tokens and cloud-init scripts

- `internal/cloud`. Routes `GET/POST /cloud-tokens`, `GET/PATCH/DELETE /cloud-tokens/{uuid}`,
  `POST .../validate` (an action), the same for `/cloud-init-scripts` without validate
  ([routes/api.php#L141-L152](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L141-L152)). Team admins and owners only.
- Creating a cloud token **calls the cloud's API** with it (400 "Invalid <provider> token…",
  [CloudProviderTokensController.php#L35-L72](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/CloudProviderTokensController.php#L35-L72)): the
  acceptance tests skip unless `COOLIFY_TEST_CLOUD_PROVIDER` and `COOLIFY_TEST_CLOUD_TOKEN` are
  set. Update accepts only `name`, so a new token replaces the cloud token. The attribute is
  `cloud_provider` (`provider` is reserved in Terraform). The token is hidden without
  `read:sensitive`. Delete answers 400 while servers use the token.
- Cloud-init `script` must start with `#!` or be YAML that Symfony parses (422,
  [ValidCloudInitYaml.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Rules/ValidCloudInitYaml.php)); it is encrypted and hidden like a
  secret, and TrimStrings trims it: the provider keeps it from state (Sensitive, `script_wo` pair).

### Database backups

- `internal/databasebackup`: `coolify_database_backup`. Routes `GET/POST /databases/{uuid}/backups`,
  `PATCH/DELETE .../backups/{scheduled_backup_uuid}` ([routes/api.php#L366-L374](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L366-L374)).
  No GET of one backup: Read lists (items have `s3_storage_uuid` and `s3_storage_uuids`, primary
  first). Create answers 201 `{uuid, message}`, update 200 `{message}`: both read back from the list.
- Same allowed fields for create and update ([DatabasesController.php#L1107](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L1107)). Unlike
  scheduled tasks, `enabled` needs **no** `deploy`; only `backup_now` does (an action). Tests use
  the frequency `0 0 1 1 *` so no backup runs in CI. `frequency` uses `validate_cron_expression`.
- Only PostgreSQL, MySQL, MariaDB, MongoDB, ClickHouse and SQLite: Redis, KeyDB and Dragonfly answer
  422 "Scheduled backups are not supported for this database type.".
- Create defaults `enabled=true`, `save_s3=false`; an empty `databases_to_backup` becomes the
  type's database name. `databases_to_backup` goes through `validateDatabasesBackupInput`
  (`common.DatabasesToBackup()`). S3 rules: `s3_storage_uuid` must be in `s3_storage_uuids`,
  `save_s3` needs a storage, `disable_local_backup` needs `save_s3` (provider `ValidateConfig`);
  the provider always sends both storage fields.
- Delete answers 200 and deletes the executions and local files; S3 copies stay (the provider does
  not send `?delete_s3=true`). Deleting an S3 storage removes it from backups (drift).

### Integration tokens and DNS

- `internal/integration` (`coolify_integration_token`) and `internal/dns` (`coolify_application_dns`,
  `coolify_service_dns`, data source `coolify_dns_zone`). Routes `GET/POST /security/integration-tokens`,
  `GET/PATCH/DELETE .../{uuid}`, `POST .../sync-zones` (an action), `GET /dns/zones`; records
  `GET/POST /applications|services/{uuid}/dns`, `POST .../dns/replace`, `DELETE .../dns/{hostname}`
  ([routes/api.php#L133-L139](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L133-L139)). No `deploy` gate; tokens need a team admin.
- Coolify **checks every new token with the provider** (Cloudflare, Doppler, Infisical, Vault: 400
  refused, 502 unreachable, [IntegrationTokenValidator.php#L12-L31](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Services/IntegrationTokenValidator.php#L12-L31))
  and creates records at Cloudflare: the acceptance tests skip unless `COOLIFY_TEST_CLOUDFLARE_TOKEN`
  and `COOLIFY_TEST_CLOUDFLARE_ZONE` are set (`_validation` runs and needs outbound internet).
- The attribute `type` is Coolify's `provider` (reserved in Terraform). GET returns only `uuid, name,
  provider, capabilities` (+ Cloudflare flags): the token and the metadata (`base_url`, `client_id`,
  `namespace`, `timeout`) come from the state. A changed connection setting needs the token again
  (422 otherwise): the provider sends it. Delete answers 409 while records or secret managers use
  the token; Coolify releases records of a deleted parent in a background job, so Delete retries
  the 409 for up to 2 minutes.
- Records: the hostname is lower-cased without a final dot and must be a host of the parent's
  domains; the address must be a public address of the server (localhost takes them from the
  instance settings). Create answers 201 `{record}`; a different existing record at Cloudflare
  answers 409 with `conflict` — `POST .../dns/replace` overwrites it, which the provider does only
  with `replace_existing_record = true` or for a record Coolify already manages. Release answers
  422 while the parent still uses the hostname: Delete then only drops the state (with a warning).
  Import ID `<parent_uuid>/<hostname>[/<address>]`.

### Settings (notifications, team, instance email)

- One implementation for objects Coolify cannot create or delete: `common.NewSettingsResource`
  (`internal/common/settings.go`), used by `internal/notification` (6 channels), `internal/team`
  and `internal/setting`. Create = PATCH of the configured values (no PATCH when nothing is set:
  Coolify refuses an empty body), Update = PATCH of changed values, Read = GET, **Delete only
  removes the state** (resetting would turn off notifications others rely on). Import IDs are
  fixed: the channel name, `team`, `instance`.
- Routes `GET/PATCH /team`, `/notifications/{email,discord,slack,telegram,pushover,webhook}`,
  `/settings/email` ([routes/api.php#L79-L98](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L79-L98)). PATCH of
  `/settings/email` needs **`write:sensitive`** and a root-team token of an instance admin: those
  tests skip unless `COOLIFY_TEST_WRITE_SENSITIVE=1`.
- Notification PATCH allows the model's `$fillable` and answers 200 with the object
  ([NotificationsController.php#L255-L303](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/NotificationsController.php#L255-L303)); the spec has
  no body fields for it (`TestSettingsFieldsMatchSpec`). Secrets and some plain fields (SMTP host,
  Telegram chat and thread ids) are hidden without `read:sensitive`: kept from state. Webhook URLs
  go through the DNS check of `SafeWebhookUrl`, the team SMTP host through `SafeSmtpHost`.
- No test message is sent, but an enabled channel gets real notifications and Coolify turns a
  channel off after 3 failed deliveries (drift): **acceptance tests never enable a channel**.
- `PATCH /team` accepts **only** `is_build_server_fallback_enabled` and `scan_images_on_new_servers`
  ([TeamController.php#L263-L294](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/TeamController.php#L263-L294)): the team name and description
  are read-only in the API.

### Server settings

- `internal/serversetting`: `coolify_server_docker_cleanup`, `_log_drain`, `_sentinel`,
  `_image_scanning`, `_cloudflare_tunnel`, `_proxy` (separate resources, decided with the user).
  `GET` (`read`) and `PATCH` (`write`) on `/servers/{uuid}/<setting>` ([routes/api.php#L178-L217](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L178-L217));
  `log-drains` and `sentinel` PATCH also need **`deploy`** (those tests skip unless
  `COOLIFY_TEST_DEPLOY=1`; `_noDeploy` tests prove the 403 in CI). Run, enable/disable, proxy
  configuration (PUT) and restart are actions.
- Each PATCH has an allowed-fields check and answers 200 with the GET shape. Create GETs and PATCHes
  only configured values that differ; Update PATCHes only changed values (every log-drain PATCH
  restarts the drain, image scanning pulls the scanner). Delete removes the state only.
- Docker cleanup: `validate_cron_expression`, a named frequency is stored as its cron (the state
  keeps the configured form); turning on `delete_unused_volumes` needs `deploy`. Sentinel cannot be
  enabled through the API (`is_sentinel_enabled` is read-only). Cloudflare Tunnel is only a flag;
  localhost answers 422; turning it off sets the server `ip` back to `ip_previous` (drift on
  `coolify_server`). Proxy: `redirect_url` goes through the DNS check; resolver `none` or null is
  returned as null; `proxy_type` stays in `coolify_server`.
- Secrets (log drain keys and custom config, sentinel token, MaxMind key) are hidden without
  `read:sensitive`: kept from state, with `_wo` pairs. Tests use a server at
  `COOLIFY_TEST_SSH_HOST` that is never validated, so Coolify runs nothing on it.

### Server registries, additional destinations, service containers

- `coolify_server_registry` (`internal/server`): `GET /servers/{uuid}/registries` needs
  **`read:sensitive`** (also for a refresh), `POST` needs `write` **and `deploy`**, `DELETE
  .../registries/{registry}` needs `delete` ([routes/api.php#L209-L212](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L209-L212)).
  POST runs a real `docker login` over SSH (400 on failure; a second login replaces the first) on a
  functional server; GET reads `~/.docker/config.json` (password never returned; `error` when the
  server is not reachable: the provider keeps the state and warns). The registry is normalized
  (lower case, no scheme/path, Docker Hub aliases become `docker.io`): the provider refuses other
  forms. Import ID `<server_uuid>/<registry>`. Tests skip unless `COOLIFY_TEST_REGISTRY*` and
  `COOLIFY_TEST_DEPLOY=1` are set.
- `coolify_application_destination` (`internal/application`): `GET/POST /applications/{uuid}/destinations`,
  `DELETE .../{destination_uuid}` ([ApplicationsController.php#L6792](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L6792)).
  An attachment (RequiresReplace). Coolify refuses a destination on the **same server** as the
  primary one (422), compose apps, apps with persistent storage and mixed Traefik/Caddy proxies:
  the tests validate a second server at `COOLIFY_TEST_SSH_HOST` (slow, up to 3 minutes each).
- `coolify_service_application` / `coolify_service_database` (`internal/service`): settings of the
  containers Coolify makes from the compose file, `GET/PATCH /services/{uuid}/applications|databases/{sub_uuid}`;
  settings pattern (Delete only removes state), identity `service_uuid` + `name` (the compose key).
  Every PATCH rewrites the service's compose (`updateCompose()`); nothing restarts. A changed
  database `is_public` needs `deploy`. `url`/`noindex_domains` are left out: `coolify_service.urls`
  owns them.

### Secret managers

- `internal/secretmanager`: `coolify_{application,service,database}_secret_manager` and the data
  sources `coolify_<kind>_secret_manager_keys`. Routes `GET/PATCH/DELETE /{applications|services|databases}/{uuid}/secret-manager`,
  `GET .../keys` (needs **`write`**), `POST .../references` and `.../import`
  ([routes/api.php#L276-L283](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L276-L283)).
- PATCH is an upsert (`updateOrCreate`) that replaces token and settings, allows only
  `integration_token_uuid` and `settings`, and does **not** contact the secret manager. Settings
  per provider: Doppler `dp.sa.` project + config, Doppler `dp.st.` none (others are dropped and
  stored as null), Infisical project_id + environment (+ secret_path), Vault mount + path. An
  unknown token or one without the `secrets` capability answers 404. Create GETs first and refuses
  an existing link (import it instead), and uses `available_tokens` to refuse settings of the
  wrong provider, because Coolify drops them silently.
- DELETE answers 404 "The resource has no secret manager source." without a link; `{vault.*}`
  env vars stay and fail the next deploy. A token cannot be deleted while links exist (409).
- `keys` returns only names, sorted; each read calls the secret manager and writes an audit entry.
  `references` (one `KEY={{vault.KEY}}` env var) and `import` are left out: the env var resources
  do the same declaratively; `import` can become an action. Tests need a real secret manager:
  `COOLIFY_TEST_SECRET_MANAGER_*`.

### Cloud servers

- `internal/cloudserver`: `coolify_{hetzner,digitalocean,vultr,hostinger}_server` (one implementation,
  a `cloudKind` per cloud) and 19 catalog data sources (`coolify_hetzner_locations`, ...). Routes
  `POST /servers/{hetzner,vultr,digitalocean,hostinger}` and the catalogs `GET /<cloud>/<list>`
  ([routes/api.php#L228-L253](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L228-L253)); afterwards a normal server
  (`GET/PATCH/DELETE /servers/{uuid}`).
- Create **buys a machine** with the cloud token (201 `{uuid, <machine id>, ip}`; 502 when the cloud
  refuses; Hostinger 202 without uuid while an order waits for payment). `deploy` is needed for
  `cloud_init_script`, extra SSH key ids, Hostinger's post-install script and `instant_validate`
  (which defaults to whether the token has `deploy`). The create takes no description, role or
  proxy: the provider PATCHes them right after, and a failure after the machine exists is a
  **warning, not an error** (an error would taint the server and buy a second machine).
- PATCH cannot change the cloud token, and a new token value replaces the `coolify_cloud_token`:
  `cloud_token_uuid` therefore changes only the state (no replace cascade). Machine fields
  replace, except right after an import. GET returns the token only as an integer id.
- DELETE `?delete_from_provider=true` (default here, needs `deploy`) deletes the machine for
  Hetzner, DigitalOcean and Vultr; Hostinger cannot be cancelled through Coolify (422), so the
  provider only removes it from Coolify and warns. DO, Vultr and Hostinger store the placeholder IP
  `1.2.3.4` until the cloud has one: `ip` is null then. The DO/Vultr/Hostinger creates wait for the
  IP inside the request: the client gives them 5 minutes (`slowRequestTimeout`), other requests 60 s.
- Tests: server tests buy machines and skip unless `COOLIFY_TEST_CLOUD_PROVIDER`,
  `COOLIFY_TEST_CLOUD_TOKEN` and `COOLIFY_TEST_CLOUD_SERVERS=1` are set (Hostinger server tests
  always skip: no cancel); catalog tests need only the cloud token.

### Actions

- `internal/actions` (named `actions`, not `action`: the framework package is `action`), registered
  in `CoolifyProvider.Actions` (Terraform >= 1.14). 14 actions: `coolify_deploy`, `coolify_start`,
  `coolify_stop`, `coolify_restart`, `coolify_validate_server`, `coolify_validate_s3_storage`,
  `coolify_validate_cloud_token`, `coolify_run_database_backup`, `coolify_run_scheduled_task`,
  `coolify_run_docker_cleanup`, `coolify_run_storage_backup`, `coolify_restart_proxy`,
  `coolify_sync_dns_zones`, `coolify_import_secret_manager_keys`. Never: `POST /disable`,
  `/mcp/enable|disable`; clone, rollback, migrate, server transfer and database import stay out.
- terraform-plugin-testing has no `-invoke` step: tests run actions with
  `lifecycle { action_trigger { events = [after_create] } }`. Most actions need `deploy`; their
  acceptance tests skip without `COOLIFY_TEST_DEPLOY=1` and `_noDeploy` tests prove the 403.
- `POST /deploy` ([DeployController.php#L381](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DeployController.php#L381)) takes `uuid`, `tag`,
  `force`; unknown uuids are left out of the answer (404 only when none is found); refusals are
  200 entries without a `deployment_uuid`. `GET /deployments/{uuid}` status: queued,
  in_progress, finished, failed, cancelled-by-user, skipped: `wait` polls it (applications only:
  services and databases start without a deployment).
- Start/stop/restart: `POST /<kind>/{uuid}/start|stop|restart` (`deploy`); services and databases
  answer 400 "… is already running/stopped." (a warning in the action); databases 409 while
  another start runs. There is no "backup now" route: the action PATCHes the backup with
  `backup_now: true`. Server, S3 and cloud token validation need only `write`; S3 and cloud token
  validation answer at once `{valid, message}` (S3 saves `is_usable`).
- CI sets `API_FAILED_REQUEST_RATE_LIMIT=1000`: the refusal tests send many 403s on purpose, and
  Coolify blocks a token after 30 failed requests a minute (1, 5, then 15 minutes).

### Lookups

- `coolify_team`, `coolify_team_members` (`internal/team`), `coolify_destinations`,
  `coolify_server_domains`, `coolify_server_resources` (`internal/server`), `coolify_resources`
  (`internal/project`), `coolify_github_app_repositories`, `coolify_github_app_branches`
  (`internal/gitapp`). All need only `read`.
- Team routes show only the token's team (`/teams/{id}` answers 404 for others); member lists
  hide the role (`pivot`), so members are `{id, name, email}` (emails are personal data in the
  state, [TeamController.php#L331-L346](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/TeamController.php#L331)).
- `/servers/{uuid}/domains` groups hosts (without scheme/port/path) by IP; localhost uses the
  instance's `public_ipv4`/`public_ipv6` or `host.docker.internal`; it covers applications whose
  primary destination is on the server and service containers
  ([ServersController.php#L368-L478](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L368)). `/resources` and
  `/servers/{uuid}/resources` add `status` and `type` (`application`, `service`,
  `standalone-<engine>`).
- GitHub repositories and branches: Coolify makes an installation token and asks GitHub on
  **every read** (500 on failure); only apps of the token's team; branches are GitHub's first page
  (30). Tests skip without `COOLIFY_TEST_GITHUB_APP` (the app name) and `COOLIFY_TEST_GITHUB_REPOSITORY`.
- The nginx in the Coolify container answers its own 403 (HTML) to any path with a segment that
  starts with a dot, before Coolify sees the request (found in CI with `acme/.github`): every
  user value that goes into a URL path must refuse a leading dot at plan time.

### Migration from the community providers

- `common.MoveFrom` (`internal/common/move.go`): each mover copies only the identity of a
  coolify-terraform (`registry.terraform.io/coolify-terraform/coolify`) or SierraJC
  (`registry.terraform.io/sierrajc/coolify`) resource (strings or JSON numbers into String or
  Int64 attributes, `Fixed` values, `When`/`WhenValue` to pick one of our types); the refresh after
  the move reads the rest. Unit tests use `acctest.CheckMoveState`. Guide:
  `templates/guides/migrate-from-community-providers.md.tmpl` (rendered to `docs/guides/`).
- Terraform refuses a `moved` block whose `from` and `to` are the same address ("Redundant move
  statement"): both providers use the `coolify_` prefix, so the resource name must change.
  Terraform calls `MoveResourceState` for the same type of another provider (it takes the source
  provider from the state). The framework does not configure the resource before `MoveState`: no
  API client there.
- coolify-terraform's `endpoint` has no `/api/v1` (ours and SierraJC's have it).
- Does not move: shared variables with scope `environment` (their value is a name or a uuid),
  storage backup schedules (Coolify cannot read them), `resource_tag` (use `tags`), SierraJC's
  `application_envs`/`service_envs`, and the action-like resources: `removed {}` and import.
  The end-to-end test `TestAccProject_migration` (coolify-terraform 0.1.37 from the Registry)
  runs only with `COOLIFY_TEST_MIGRATION=1`.

### Scheduled tasks

- `internal/scheduledtask`: one implementation for `coolify_application_scheduled_task` and
  `coolify_service_scheduled_task`. Routes `GET/POST /applications|services/{uuid}/scheduled-tasks`,
  `PATCH/DELETE .../scheduled-tasks/{task_uuid}` (read/write/write/delete,
  [routes/api.php#L480-L492](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L480-L492)).
  No GET of one task: Read lists. `execute` (needs `deploy`) and `executions` are actions and logs.
- Allowed fields: `name, command, frequency, container, timeout, use_shell, enabled`
  ([ScheduledTasksController.php#L81-L91](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ScheduledTasksController.php#L81-L91));
  defaults timeout 300, use_shell and enabled true. Create (201) and update (200) answer the whole
  task, so there is no read-back. Update `fill()`s the sent fields: `container` is always sent, null clears it.
- `frequency` must pass `validate_cron_expression()` (422 "Invalid cron expression or frequency
  format."): Coolify's named frequencies or a 5-field cron that poliander/cron accepts and that
  can occur; `common.Frequency()` ports it (`internal/common/frequency.go`).
- An **enabled** task needs the `deploy` ability (403) on create and on every update while it
  stays enabled ([#L42-L49](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ScheduledTasksController.php#L42-L49)):
  the CI tests use `enabled = false`.
- `command` is hidden without `read:sensitive`
  ([#L19-L32](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ScheduledTasksController.php#L19-L32)):
  kept from the state. The name goes through `strip_tags`: `<` is refused. Coolify disables a task
  after 10 failed runs in a row over 24 hours; the next apply enables it again.

## Before you commit

```shell
go build ./...
go vet ./...
gofmt -l .            # must print nothing
make lint             # golangci-lint
go test ./... -count=1
go generate ./...     # then git status must show no changes in docs/ or examples/
go tool -modfile=tools/govulncheck/go.mod govulncheck ./...
jactionlint           # only when .github/ changed (profile in .github/jactionlint.yaml)
```

## CI and releases

`.github/workflows/ci.yaml` runs every check above on each pull request and push to main,
the emulator tests on Terraform 1.14 to 1.17 and OpenTofu 1.13, and the acceptance tests against a throwaway
Coolify that the job starts on its own runner (`.github/scripts/coolify-up.sh`: files from the
release's commit, a token with `read`, `write` and `delete`; on v4.5 `read`, `write`, `deploy`
and `COOLIFY_TEST_DEPLOY=1`), once for each supported Coolify minor version (the matrix in
`ci.yaml`: the newest patch and its full commit) and each group of packages
(`.github/scripts/acceptance-packages.sh`; a new package goes into the group `rest` by itself).
The group `full` runs the packages whose tests need more permissions with a token that has all
of them (`COOLIFY_TEST_DEPLOY`, `_READ_SENSITIVE`, `_WRITE_SENSITIVE` set): a test step that
proves a refusal without `deploy` takes `SkipFunc: acctest.WithDeploy`. The `migration` job runs the end-to-end
migration test in a job of its own (it runs a third-party provider). No test job uses a secret,
so pull requests from forks get the same checks. A new Coolify version: new `api/openapi.json`
and table, and a new line in the matrix.
The `fuzz` job fuzzes every target for 30 s, and the workflows job runs jactionlint and
shellcheck (`koalaman/shellcheck`, pinned by digest) on `.github/scripts/`.
`nightly.yaml` runs every night (and by hand): the acceptance groups against the newest Coolify
release with `COOLIFY_TEST_RANDOM=15`, the emulator random tests with 100 cases, the fuzz
targets for 4 minutes each, and govulncheck. It does not block a push or a release; a failure
there means a new Coolify release changed something, or a new random or fuzz case or advisory.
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

Release: add a `## X.Y.Z (date)` section to `CHANGELOG.md`, then push the tag `vX.Y.Z` on a
commit of main. The workflow refuses tags that are not on main or have no changelog section.

## Check your work with the devkit

The devkit (`../terraform-devkit`) runs the same checks as its UI from the command line. Run it
from the devkit folder; `--json` prints one JSON document (progress goes to stderr). Exit code:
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
