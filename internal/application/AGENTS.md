# Applications: facts for agents

`internal/application` holds `coolify_application`, `coolify_application_destination` and the
application data sources.

Also for this package:
- "Server registries, additional destinations, service containers" in
  [`internal/server/AGENTS.md`](../server/AGENTS.md).

## Applications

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

## Applications: the whole API (2026-12-01)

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

## Data sources of applications, databases, services

- `GET /applications`, `GET /databases`, `GET /services` (`read`) return every row, no paging;
  the only filter is `?tag=` on applications. Application list items equal the GET (same
  `removeSensitiveData`). The database list merges all types and adds `backup_configs`; each item
  has `database_type` (`standalone-postgresql`; the data source shows `postgresql`). The service
  list does not load `applications`/`databases`, so a name lookup reads the service again by uuid
  ([ServicesController.php#L297](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L297)).
- `status` is `<state>:<health>` for applications and databases (`exited:unhealthy` when new) and
  an aggregate for services (`exited`). Docker image applications store the placeholders
  `coollabsio/coolify` / `main` as git repository and branch: the data source shows null there.

## Secrets: git HTTPS, basic auth, webhooks

`git_https_username` needs `git_https_password` (422 "The git_https_password is required with
git_https_username.",
[ApplicationsController.php#L1934-L1939](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L1934));
an update clears the username when the password is sent empty. With `read:sensitive`, GET returns
the basic auth password and the webhook secrets, but never `git_https_password`
([#L130-L152](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L130)).
