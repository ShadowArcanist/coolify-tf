# 02 `coolify_server` and `coolify_server_destination`

A server is a machine that Coolify reaches over SSH with a `coolify_private_key`. A
destination is a Docker network on a server; applications, databases and services are
deployed to a destination. Both are needed before 04-06.

Acceptance tests need a server that Coolify can reach over SSH from inside CI. Do
[10-ci-test-infrastructure.md](10-ci-test-infrastructure.md) first (or in the same change).

## `coolify_server`

### API (v4.7.10), [ServersController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php)

| Operation | Route | Ability | Controller |
|---|---|---|---|
| list | `GET /servers` | read | [#L156](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L156) |
| get | `GET /servers/{uuid}` | read | [#L217](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L217) |
| create | `POST /servers` | write | [#L545](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L545) |
| update | `PATCH /servers/{uuid}` | write | [#L767](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L767) |
| delete | `DELETE /servers/{uuid}` | delete (+ deploy with `force`) | [#L1044](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1044) |
| validate | `POST /servers/{uuid}/validate` | write | [#L1224](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1224) |

Routes: [routes/api.php#L168-L206](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L168-L206).
Cloud servers (`POST /servers/hetzner`, `/servers/digitalocean`, `/servers/vultr`,
`/servers/hostinger`) are other create variants: later, see [08](08-other-resources.md).

### Fields

- Create `$allowedFields`: `name, description, ip, port, user, private_key_uuid, server_role,
  is_build_server, instant_validate, proxy_type, ssh_host_key`.
- Update `$allowedFields` adds: `concurrent_builds, dynamic_timeout, deployment_queue_limit,
  server_disk_usage_notification_threshold, server_disk_usage_check_frequency,
  server_disk_usage_notification_interval_hours, connection_timeout, is_terminal_enabled,
  wildcard_domain, public_ipv4, public_ipv6, server_timezone, backup_compression_cpu_percentage`.
  The spec lacks `is_terminal_enabled`; the controller allows it.
- The update-only fields cannot be set on create. Create must POST, then PATCH the rest (save
  the uuid first). `ssh_host_key` is create-only: changing it needs RequiresReplace, or the
  `reset-server-host-key` route **(verify)**.
- GET returns many of these under a nested `settings` object (`get-server-by-uuid` in the
  spec: `id, uuid, name, description, ip, user, port, proxy, proxy_type, ..., settings`).
  Map from `settings` where needed (verify every field: some are on the server, some in
  `settings`).

### Behavior to handle

- 400 "A server with this IP/Domain and SSH port is already in use."
- 400 "Server limit reached for your subscription." (cloud only).
- `instant_validate` dispatches an async `ValidateServer` job: create answers before
  validation ends. Do not wait by default. If a `validate` attribute or wait is added, poll
  `settings.is_reachable` / `is_usable` **(verify names)** with a timeout.
- `server_role`: a server with resources cannot become a build server (422).
- `private_key_uuid` points to a `coolify_private_key`: Coolify refuses to delete that key
  while the server uses it, so Terraform's dependency order (server deleted first) matters.
- **Delete** ([#L1044](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServersController.php#L1044)):
  - 400 "Server has resources. Use ?force=true ..." when resources exist and no `force`.
  - `force=true` and `delete_from_provider=true` need the **`deploy`** token ability. The CI
    token has only `read, write, delete`. Do not send `force` by default; if offered, make it
    an explicit attribute and document the ability.
  - 400 "Local server cannot be deleted." (the server with id 0, the Coolify host itself).
  - Other query options: `remove_ssh_key`, `remove_resources_from_server`. Default: send none.
- The localhost server (id 0) exists on every instance: users import it, they do not create
  it. Delete must refuse it with a clear message instead of a 400 from Coolify **(optional)**.

### Schema proposal (first version)

Required: `name`, `ip`, `private_key_uuid`. Optional: `description`, `port` (default 22),
`user` (default root), `proxy_type`, `is_build_server`, `server_role`, `instant_validate`
(write-only behavior: not read back; or leave it out at first). Computed: `uuid`.
Add the update-only settings in a second step, each tested.

## `coolify_server_destination`

### API (v4.7.10), [DestinationsController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php)

| Operation | Route | Ability | Controller |
|---|---|---|---|
| list | `GET /destinations`, `GET /servers/{server_uuid}/destinations` | read | [#L84](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php#L84), [#L119](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php#L119) |
| get | `GET /destinations/{uuid}` | read | [#L154](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php#L154) |
| create | `POST /servers/{server_uuid}/destinations` | write | [#L199](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php#L199) |
| update | `PATCH /destinations/{uuid}` (only `name`) | write | [#L349](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php#L349) |
| delete | `DELETE /destinations/{uuid}` | delete | [#L423](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DestinationsController.php#L423) |

### Behavior to handle

- Create fields: `name`, `network` (required, `^[a-zA-Z0-9][a-zA-Z0-9._-]*$`, max 255), `type`.
  `network` and `type` cannot be updated: RequiresReplace. `server_uuid` too.
- `type` must match the server (standalone Docker or Swarm): 422 "Destination type must be
  ... for this server."
- The network must be new: `bridge`, `host`, `none` and networks that already exist on the
  server are refused (422). Coolify connects to the server over SSH to check this:
  400 "Server is not functional." when the server is not validated. So acceptance tests need
  a validated, reachable server.
- 409 "A destination with this network already exists on the server."
- Delete: 409 "Destination has attached resources, detach first."
- Every validated server has a default destination (network `coolify`). Expose it through a
  data source ([03](03-data-sources.md)) rather than asking users to create one.

## Tests

- Server: `_basic` (create with a reachable host from [10](10-ci-test-infrastructure.md)),
  `_update` (name, description, port/user), `_replace` (fields without update), `_import`,
  `_disappears`, `_validation` (duplicate ip+port), `_readBackFails`.
- Destination: same set; `_basic` needs a validated server.
- Emulator: servers and destinations with the 400/409/422 answers above. The emulator cannot
  check SSH; let tests set "functional" directly.
