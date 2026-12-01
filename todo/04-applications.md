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

## Done: first version (2026-11-30)

`coolify_application` with `docker_image {}` and `git_public {}`, name, description, domains,
ports_exposes, health_check and limits; 46 acceptance tests green. The verified API facts are in
`internal/application/AGENTS.md` "Applications".

## Done: the whole API (2026-12-01)

GitHub/Gitea app sources, about 70 more attributes, domains with ports, `noindex_domains`,
`autogenerate_domain`, move in place, destroy options. Facts in `internal/application/AGENTS.md` "Applications: the whole
API". Compose domains and `force_domain_override` done too. Open: switching an existing app to
`dockercompose` (Coolify loads the compose file only on create or deploy).

## Next steps (as written before)

1. The other sources: `dockerfile {}` and `deploy_key {}` are done (2026-11-30). Open:
   `github_app {}` and `gitea_app {}` (need the GitHub/Gitea app data sources of
   [03](03-data-sources.md); emulator tests only, they need real accounts).
2. More fields in small, tested groups: `base_directory`/`publish_directory` (Coolify adds a
   leading `/`), `install/build/start_command` (hidden without `read:sensitive`: keep from
   state), `ports_mappings`, `is_static`/`is_spa`, `custom_labels`, `http_basic_auth` (secret:
   write-only pair), `git_commit_sha`, `watch_paths`, the setting flags.
3. Domains with a port (Coolify moves the port into `domain_port_overrides`) and an app without
   any domain (`autogenerate_domain = false`).
4. Moving to another environment with `POST /applications/{uuid}/move` instead of a replace.
5. Delete options (`delete_volumes` and the others) as destroy-time attributes.
6. Deploys: [09](09-actions-and-out-of-scope.md).

## Tests

- One `TestAccApplication_*` set per variant that CI can run without third-party accounts:
  Docker image and public git (a small public repository). GitHub/Gitea App and deploy key
  variants need secrets: emulator tests only, or a separate opt-in job.
- `_update` must cover a field of every group; `_replace` the create-only fields;
  `_validation` the base64 and domain cases.
- Deploys are not part of these tests (no `deploy` ability in CI).
