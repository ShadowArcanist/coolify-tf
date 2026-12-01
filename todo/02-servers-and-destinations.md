# 02 `coolify_server` and `coolify_server_destination`: open points

A server is a machine that Coolify reaches over SSH with a `coolify_private_key`. A
destination is a Docker network on a server; applications, databases and services are
deployed to a destination. Both are needed before 04-06.

CI can reach servers over SSH since 2026-11-30 (see [10](10-ci-test-infrastructure.md)).

## `coolify_server` (done)

Done on 2026-11-30; the facts are in `internal/server/AGENTS.md` "Servers". Open points for a later step:

- The update-only settings (`concurrent_builds`, `dynamic_timeout`, `deployment_queue_limit`,
  `server_disk_usage_*`, `connection_timeout`, `is_terminal_enabled`, `wildcard_domain`,
  `public_ipv4`, `public_ipv6`, `server_timezone`, `backup_compression_cpu_percentage`): set
  them with a PATCH after the create, each with a test.
- `ssh_host_key` (create only, Coolify normalizes it and returns only fingerprints).
- A `force` delete option (needs the `deploy` permission).
- Cloud servers (`/servers/hetzner` and others): [08](08-other-resources.md).

## `coolify_server_destination` (done)

Done on 2026-11-30; the facts are in `internal/server/AGENTS.md` "Destinations". Open point: a server and its
destination in one apply fail (400 "Server is not functional."), because the validation of the
server runs in the background. A `wait_for_validation` option on `coolify_server` (poll
`is_usable` with a timeout) would fix it; ask the user first.
