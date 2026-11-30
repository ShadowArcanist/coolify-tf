# 02 `coolify_server` and `coolify_server_destination`

A server is a machine that Coolify reaches over SSH with a `coolify_private_key`. A
destination is a Docker network on a server; applications, databases and services are
deployed to a destination. Both are needed before 04-06.

CI can reach servers over SSH since 2026-11-30 (see [10](10-ci-test-infrastructure.md)).

## `coolify_server` (done)

Done on 2026-11-30; the facts are in AGENTS.md "Servers". Open points for a later step:

- The update-only settings (`concurrent_builds`, `dynamic_timeout`, `deployment_queue_limit`,
  `server_disk_usage_*`, `connection_timeout`, `is_terminal_enabled`, `wildcard_domain`,
  `public_ipv4`, `public_ipv6`, `server_timezone`, `backup_compression_cpu_percentage`): set
  them with a PATCH after the create, each with a test.
- `ssh_host_key` (create only, Coolify normalizes it and returns only fingerprints).
- A `force` delete option (needs the `deploy` permission).
- Cloud servers (`/servers/hetzner` and others): [08](08-other-resources.md).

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

- Destination: `_basic`, `_update`, `_replace`, `_import`, `_disappears`, `_validation`,
  `_readBackFails`. `_basic` needs a validated server: the localhost server (validated at
  start, network `coolify`) or a `coolify_server` with `instant_validate` (see
  `TestAccServer_validate`).
- Emulator: destinations with the 400/409/422 answers above. The emulator cannot check SSH;
  let tests set "functional" directly.
