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

## Decide first (ask the user)

1. **One resource or one per variant.** Proposal: one `coolify_application` with exactly one
   source block (`git_public {}`, `github_app {}`, `gitea_app {}`, `deploy_key {}`,
   `dockerfile {}`, `docker_image {}`). Changing the block type forces a replace.
2. **Flat attributes or groups.** Proposal: nested attributes for groups that belong together:
   `health_check {}`, `limits {}`, `http_basic_auth {}`, `gpu {}`, `webhooks {}`; flat for the rest.
3. **First version scope.** Proposal: the fields of the Docker image variant plus the public
   git variant, health check and limits. Add the rest in small, tested steps.

## Tests

- One `TestAccApplication_*` set per variant that CI can run without third-party accounts:
  Docker image and public git (a small public repository). GitHub/Gitea App and deploy key
  variants need secrets: emulator tests only, or a separate opt-in job.
- `_update` must cover a field of every group; `_replace` the create-only fields;
  `_validation` the base64 and domain cases.
- Deploys are not part of these tests (no `deploy` ability in CI).
