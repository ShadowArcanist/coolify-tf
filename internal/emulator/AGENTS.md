# Emulator: facts for agents

`internal/emulator` is an in-memory Coolify API (the tag in [`api/README.md`](../../api/README.md))
for the emulator tests: `emulator.go` has the routing and the shared checks, one file per API area.

## Rules

- The cloud catalogs are `fakeapis.Catalogs` (`internal/fakeapis`), shared with the fake clouds
  of CI: change them there, and only with objects that Coolify passes through unchanged.

- The emulator copies Coolify: allowed fields, validation messages, status codes and answer shapes
  of the controller at the tag. When you change it, cite the controller lines in a comment.
- It fails the test on any 4xx/5xx answer except 404 on GET/DELETE, and checks each request
  against `api/openapi.json` (`spec.go`). See "Resource contract" and "Contract and coverage tests"
  in the root [`AGENTS.md`](../../AGENTS.md).
- It answers the routes of `client.TestedVersion`; `SetVersion` changes only its `GET /version`
  (root `AGENTS.md` "Coolify versions").
- The general quirks that every file copies (allowed fields, empty JSON, trimmed strings, errors)
  are in the root `AGENTS.md` "Coolify API quirks". `strings.go` has the string handling of every
  request.

## Facts of each area

The facts that a file copies are in the `AGENTS.md` of the package that owns the area:

| Emulator file | Facts |
|---|---|
| `actions.go` | [`internal/actions/AGENTS.md`](../actions/AGENTS.md) |
| `applications.go`, `application_fields.go`, `application_compose.go` | [`internal/application/AGENTS.md`](../application/AGENTS.md) |
| `application_destinations.go`, `server_registries.go`, `service_containers.go` | [`internal/server/AGENTS.md`](../server/AGENTS.md) "Server registries, additional destinations, service containers" |
| `cloud.go` | [`internal/cloud/AGENTS.md`](../cloud/AGENTS.md) |
| `cloud_servers.go` | [`internal/cloudserver/AGENTS.md`](../cloudserver/AGENTS.md) |
| `database_backups.go` | [`internal/databasebackup/AGENTS.md`](../databasebackup/AGENTS.md) |
| `databases.go`, `moves.go` | [`internal/database/AGENTS.md`](../database/AGENTS.md) |
| `dns.go`, `integration_tokens.go` | [`internal/integration/AGENTS.md`](../integration/AGENTS.md) |
| `envs.go` | [`internal/env/AGENTS.md`](../env/AGENTS.md) |
| `git_apps.go` | [`internal/gitapp/AGENTS.md`](../gitapp/AGENTS.md) |
| `lookups.go`, `servers.go` | [`internal/server/AGENTS.md`](../server/AGENTS.md) |
| `private_keys.go` | [`internal/privatekey/AGENTS.md`](../privatekey/AGENTS.md) |
| `projects.go` | [`internal/project/AGENTS.md`](../project/AGENTS.md) |
| `s3_storages.go` | [`internal/s3storage/AGENTS.md`](../s3storage/AGENTS.md) |
| `scheduled_tasks.go` | [`internal/scheduledtask/AGENTS.md`](../scheduledtask/AGENTS.md) |
| `secret_managers.go` | [`internal/secretmanager/AGENTS.md`](../secretmanager/AGENTS.md) |
| `server_settings.go` | [`internal/serversetting/AGENTS.md`](../serversetting/AGENTS.md) |
| `services.go` | [`internal/service/AGENTS.md`](../service/AGENTS.md) |
| `settings.go` | [`internal/common/AGENTS.md`](../common/AGENTS.md) "Settings (notifications, team, instance email)" |
| `storages.go` | [`internal/storage/AGENTS.md`](../storage/AGENTS.md) |
| `tags.go` | [`internal/tag/AGENTS.md`](../tag/AGENTS.md) |
