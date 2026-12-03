# Servers: facts for agents

`internal/server` holds `coolify_server`, `coolify_server_destination`, `coolify_server_registry`,
their data sources and the lookups `coolify_destinations`, `coolify_server_domains` and
`coolify_server_resources`.

## Servers

- Routes: `POST /servers`, `GET`/`PATCH`/`DELETE /servers/{uuid}`
  ([routes/api.php#L168-L206](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L168-L206)),
  [ServersController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php):
  create [#L545](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L545),
  get [#L217](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L217),
  update [#L767](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L767),
  delete [#L1044](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1044).
- Create defaults: random name, user `root`, port 22, proxy `TRAEFIK`, role `both`.
- Settings that only update takes ([ServersController.php#L791-L807](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L791-L807),
  saved at [#L930-L940](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L930-L940)):
  the resource sends them in a PATCH right after the create, and with every update. GET returns
  them in `settings`. Defaults: `concurrent_builds` 2, `dynamic_timeout` 3600,
  `deployment_queue_limit` 25, `server_disk_usage_notification_threshold` 80,
  `server_disk_usage_check_frequency` `0 23 * * *` (`validate_cron_expression`, stored as sent),
  `server_disk_usage_notification_interval_hours` 24, `connection_timeout` 10, `server_timezone`
  `UTC` (PHP's `timezone_identifiers_list()`, `common.ValidTimezone`),
  `backup_compression_cpu_percentage` 25 (25/50/75/100), `wildcard_domain` null (Laravel `url`,
  `common.ValidURL`; null removes it). A null of the other settings is dropped (`array_filter`).
  `public_ipv4`/`public_ipv6` only since v4.7 (422 "This field is not allowed." before, so the
  provider sends them only when they are set or were set): Laravel `ipv4`/`ipv6`, stored in
  normalized form, and **ignored for the localhost server** (no error; the provider reports it).
  Same rules at v4.5.3 and v4.6.0. `is_terminal_enabled` (every version: [v4.5.3 #L777](https://github.com/coollabsio/coolify/blob/v4.5.3/app/Http/Controllers/Api/ServersController.php#L777),
  [v4.6.0 #L777](https://github.com/coollabsio/coolify/blob/v4.6.0/app/Http/Controllers/Api/ServersController.php#L777),
  [v4.7.10 #L798](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L798)): `boolean|nullable`, saved with
  `$request->boolean()` (null is false, [#L924-L928](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L924-L928)),
  default `true` (migration `2025_05_29_100258_add_terminal_enabled_to_server_settings`), in `settings` of GET in
  every version. The spec lacks it: `client.SpecMissingFields`. Not managed: `is_build_server` (deprecated,
  `server_role`).
- `ssh_host_key` (v4.7, create only; older versions answer 422 "This field is not allowed."):
  `string|nullable|max:16384`, then `ServerSetting::normalizeSshHostKeys()` keeps the `type base64` part of
  each public key or `known_hosts` line (comments, hosts, `#` and `@` lines and repeated keys go; the blob
  must decode to the same key type), else 422 "The SSH host key must contain public key lines ..."
  ([ServersController.php#L570-L583](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L570-L583),
  [ServerSetting.php#L609-L668](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/ServerSetting.php#L609-L668)); `common.NormalizeSSHHostKeys`
  copies it. Saved with source `manual` ([#L666-L672](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L666-L672)).
  GET returns `settings.ssh_host_key` (normalized), `ssh_host_key_source` and the fingerprints to every token.
  Without a key, the first connection pins the key that the server sends (source `tofu`, or `upgrade` for a
  usable server; [SshMultiplexingHelper.php#L762-L768](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Helpers/SshMultiplexingHelper.php#L762-L768)).
  A change of `ip` or `port` forgets the key ([Server.php#L200-L203](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Server.php#L200-L203)).
  The provider: the state keeps the configured form while its keys equal Coolify's; a change of the keys,
  and of `ip`/`port` while the key is set, replaces the server (the host key reset endpoint is not used);
  a removed key is an update of the state only (Coolify keeps it); Read shows only a `manual` key, and
  without a key in the state only after an import (private state `imported`), so a `tofu` key is no drift.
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
- Delete: 400 "Server has resources. Use ?force=true ..." while the server has applications (primary
  destination), databases or services (unless `force`, which needs `deploy`; [ServersController.php#L1086-L1089](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1086-L1089))
  and always for the localhost server (id 0). The provider never sends `force` and adds a hint to
  the error. `remove_ssh_key` (v4.7; older versions ignore the query, so `true` is gated) removes the public
  key of the server's private key from `~/.ssh/authorized_keys` over SSH before the delete; 422 "remove_ssh_key
  must be a boolean.", 422 "Delete the resources of the server first, then delete the server with
  remove_ssh_key." (also additional destinations), 422 "The SSH key was not removed from the server, so the
  server was not deleted: ..." ([ServersController.php#L1066-L1069](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1066-L1069),
  [#L1115-L1128](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1115-L1128)). The key stays (no SSH) when
  another server of the same user with that key is on the same host, or one of both has no pinned host key
  ([AuthorizedKeys.php#L184-L224](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Actions/Server/AuthorizedKeys.php#L184-L224)): `TestAccServer_removeSSHKey`
  uses that, so it never removes the CI key from the runner. The delete job runs `docker rm -f coolify-sentinel` on the server when it is
  functional and Sentinel is on (the default since 2025): on the CI runner that is the localhost
  server's Sentinel, so the tests leave a validated second server unreachable before they delete it.
- Every new server gets the destination `coolify` (network `coolify`) from the model's created hook
  ([Server.php#L211-L238](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Server.php#L211-L238)),
  without connecting: applications and databases can be placed on a server that was never validated.
- `server_role = "deployment"` needs a build server of the team that is reachable and usable
  (`Server::buildServers`, [Server.php#L1422](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Server.php#L1422)):
  422 "Add a usable build server before you set this server to deployments only.".
- Validation (`instant_validate`, `POST /servers/{uuid}/validate`) is the queued `ValidateServer`
  job ([ValidateServer.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Actions/Server/ValidateServer.php)): it clears
  `validation_logs`, connects once over SSH (failure: `is_reachable` false, `validation_logs` =
  "Server is not reachable. ..." with the ssh error, HTML for the UI), checks the OS, the
  prerequisites and Docker (then `is_usable` true). A server that was usable shows no change when a
  new validation works. GET returns `validation_logs` and `updated_at` to every token.
- Before v4.7 a second server at the same address is refused on any port: tests put a second
  server at a TEST-NET address (`192.0.2.10`, `192.0.2.11`), never at the SSH test host.
- Never restart or change the proxy of a server at `COOLIFY_TEST_SSH_HOST` (`proxy_type = "NONE"`
  there): it is the CI runner, and `StopProxy` runs `docker rm -f coolify-proxy`, the localhost
  server's proxy. `TestAccServer_proxyType` changes the type of a server at `192.0.2.10`.
- The localhost server (id 0, `host.docker.internal`, user from the key file name) and its
  destination `coolify` are created when Coolify starts, from `/data/coolify/ssh/keys/id.<user>@host.docker.internal`
  ([ProductionSeeder.php#L84-L160](https://github.com/coollabsio/coolify/blob/v4.7.10/database/seeders/ProductionSeeder.php#L84-L160)).
  Coolify then keeps the key in its database and removes that file.
  CI's `coolify-up.sh` makes that key and lets it log in on the runner, plus a second key for
  `coolify_server` tests (`COOLIFY_TEST_SSH_HOST`, `COOLIFY_TEST_SSH_KEY`). Tests that need a
  validated server use the localhost server (`acctest.LocalhostServerUUID`).

## Destinations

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

## Server registries, additional destinations, service containers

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
  database `is_public` needs `deploy`. `url` is left out: `coolify_service.urls` owns it.
  `noindex_domains` of service applications: `internal/service/AGENTS.md`.

## Lookups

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
