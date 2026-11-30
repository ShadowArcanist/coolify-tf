# 04 `coolify_application`

The biggest resource: about 120 fields, 6 ways to create, async deploys. Plan the schema
with the user before you write code (see "Decide first").

Needs: a project environment (`coolify_project_environment`, done), a server and destination
([02](02-servers-and-destinations.md)), and for acceptance tests a reachable server
([10](10-ci-test-infrastructure.md)).

## API (v4.7.10), [ApplicationsController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php)

| Operation | Route | Controller |
|---|---|---|
| create (public git) | `POST /applications/public` | [#L585](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L585) |
| create (GitHub App) | `POST /applications/private-github-app` | [#L803](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L803) |
| create (Gitea App) | `POST /applications/private-gitea-app` | [#L1017](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1017) |
| create (deploy key) | `POST /applications/private-deploy-key` | [#L1231](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1231) |
| create (Dockerfile) | `POST /applications/dockerfile` | [#L1414](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1414) |
| create (Docker image) | `POST /applications/dockerimage` | [#L1594](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1594) (all 6 end in one shared create function) |
| get | `GET /applications/{uuid}` | [#L2842](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L2842) |
| update | `PATCH /applications/{uuid}` | [#L3635](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L3635) |
| delete | `DELETE /applications/{uuid}` | [#L3377](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L3377) |
| move to another environment | `POST /applications/{uuid}/move` | [#L5274](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5274) |

Required fields per variant (spec): public: `project_uuid, server_uuid, git_repository,
git_branch, build_pack`; Docker image: `project_uuid, server_uuid, docker_registry_image_name`.
Read the other 4 in the spec (`create-*-application`). Every variant also takes
`environment_name` or `environment_uuid`, and `destination_uuid` (needed when the server has
more than one destination).

The shared create function has a long `$allowedFields` list
([#L1617](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1617))
plus `APPLICATION_SETTING_FIELDS`. It allows fields that the spec does not list (e.g.
`custom_network_aliases`, `health_check_type`, `health_check_command`,
`custom_nginx_configuration`, `docker_compose_raw`). The controller wins.

## Behavior to handle

- **`instant_deploy` needs the `deploy` ability** (403 "Missing required permissions:
  deploy", [#L1609-L1611](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1609-L1611)).
  Default: do not deploy. Never deploy from Create unless the user sets an attribute.
- **Deploys are async** (AGENTS.md quirk 9). An apply that changes the configuration does not
  redeploy. Decide how users redeploy: see [09](09-actions-and-out-of-scope.md).
- **`domains` is normalized** (`ValidationPatterns::normalizeApplicationDomains`,
  [#L1689-L1692](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1689-L1692)),
  and GET returns it as `fqdn`. `autogenerate_domain` defaults to true (not for
  `dockercompose`), so Coolify sets a domain when none is given. Model `domains` as
  Optional + Computed, and compare normalized values (a custom type with semantic equality,
  or refuse forms that Coolify would change). Write tests for `http://`, trailing `/`, case,
  several domains.
- **Base64 fields**: `dockerfile`, `custom_nginx_configuration`, `docker_compose_raw` must be
  sent base64 encoded (422 "The <field> should be base64 encoded."). The schema takes plain
  text; the client encodes, Read decodes.
- **Secrets**: `git_https_password`, `http_basic_auth_password`, `manual_webhook_secret_github`,
  `_gitlab`, `_bitbucket`, `_gitea`. All `Sensitive`; check what GET returns without
  `read:sensitive` (likely hidden) and add `<name>_wo` pairs like `coolify_private_key`.
- **Create-only**: `project_uuid`, `server_uuid`, the variant and its source fields
  (`github_app_uuid` and `gitea_app_uuid` are in update; verify the rest). Environment change:
  use `POST /move` in Update instead of a replace, if the move route keeps the uuid **(verify)**.
- **Delete is async**: the controller deletes the row and queues `DeleteResourceJob`
  ("Application deletion request queued."). Verify that GET answers 404 right after. Query
  options: `delete_configurations, delete_volumes, docker_cleanup, delete_connected_networks,
  delete_backups`. Choose safe defaults with the user (volumes hold data) and expose them as
  attributes that only affect destroy.
- Booleans and numbers that Coolify defaults: Optional + Computed with UseStateForUnknown, or
  Terraform shows a diff on every plan.

## Decided (2026-11-30)

1. **One `coolify_application`** with exactly one source block: `docker_image {}`,
   `git_public {}`, later `github_app {}`, `gitea_app {}`, `deploy_key {}`, `dockerfile {}`.
   Changing the block type replaces the application.
2. **First version: Docker image + public git**, with name, description, domains, ports,
   health check and limits. No deploys (CI has no `deploy` permission).
3. Groups as nested attributes (`health_check`, `limits`); flat for the rest (proposal, keep).

## Verified at v4.7.10 (shared create function [#L1599](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1599))

- **Placement**: `project_uuid` + `environment_name` or `environment_uuid` (one is required,
  422), `server_uuid`, `destination_uuid`. The destination is used **only when the server has
  more than one**; with one it is ignored. A build-only server cannot host (422). GET returns
  only `environment_id` and `destination_id` (integers): the uuids come from the state.
- **Name**: optional; missing gives `docker-image-<id>` or a name from the repository.
- **Domains** (`domains` in, `fqdn` out): `ValidationPatterns::normalizeApplicationDomains`
  on create, then `DomainPortOverrides::normalize` in the model's saving hook
  ([Application.php#L353-L438](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Application.php#L353-L438)).
  Without domains, `autogenerate_domain` (default true) sets an sslip.io-style URL after the
  create. So `domains` is Optional + Computed; read both functions before deciding how the
  provider compares them (semantic equality or a validator that refuses forms that change).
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

## Tests

- One `TestAccApplication_*` set per variant that CI can run without third-party accounts:
  Docker image and public git (a small public repository). GitHub/Gitea App and deploy key
  variants need secrets: emulator tests only, or a separate opt-in job.
- `_update` must cover a field of every group; `_replace` the create-only fields;
  `_validation` the base64 and domain cases.
- Deploys are not part of these tests (no `deploy` ability in CI).
