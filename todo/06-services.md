# 06 `coolify_service`

**Done (2026-11-30):** templates (`type`) and Compose files (`docker_compose`), name,
description, `connect_to_docker_network`, `urls`, the containers as `applications` and
`databases`. Facts in AGENTS.md "Services". Open: `force_domain_override` (409 conflicts),
`is_container_label_escape_enabled`, `redact_all_env_values_in_logs`,
`include_coolify_default_variables`, the settings of the sub-applications and sub-databases
(`/services/{uuid}/applications/{app_uuid}`), and moving with `/move`.

The rest of this file is the plan as written before; keep it for the open points.

A service is a one-click template (`type`, e.g. `plausible`) or a custom Docker Compose file
(`docker_compose_raw`). Same prerequisites as applications.

## API (v4.7.10), [ServicesController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php)

| Operation | Route | Controller |
|---|---|---|
| create | `POST /services` | [#L426](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L426) |
| get | `GET /services/{uuid}` | [#L882](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L882) |
| update | `PATCH /services/{uuid}` | [#L1232](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1232) |
| delete | `DELETE /services/{uuid}` | [#L1071](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1071) |
| move | `POST /services/{uuid}/move` | [#L2072](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L2072) |
| sub-applications / sub-databases | `GET/PATCH /services/{uuid}/applications/{app_uuid}`, `/databases/{database_uuid}` | "Service applications" and "Service databases" tags in the spec |

Create `$allowedFields`: `type, name, description, project_uuid, environment_name,
environment_uuid, server_uuid, destination_uuid, instant_deploy, docker_compose_raw,
connect_to_docker_network, urls, force_domain_override, is_container_label_escape_enabled,
redact_all_env_values_in_logs, tags`. Update (spec): `name, description, instant_deploy,
connect_to_docker_network, docker_compose_raw, urls, force_domain_override,
is_container_label_escape_enabled, redact_all_env_values_in_logs,
include_coolify_default_variables`.

## Behavior to handle

- **`type` xor `docker_compose_raw`**: 422 "You cannot provide both service type and
  docker_compose_raw." and `type` is `required_without:docker_compose_raw`. Use an
  `ExactlyOneOf` config validator. `type` is create-only (RequiresReplace);
  `docker_compose_raw` can be updated.
- `docker_compose_raw` is base64 in the request (encode in the client). Coolify rewrites the
  compose file it stores (it adds labels, networks, generated variables) **(verify)**: do not
  read it back into the configured attribute, or every plan shows a diff. Keep the configured
  value and expose the stored one as a separate computed attribute if needed.
- `instant_deploy` needs the `deploy` ability (403).
- **Domains**: `urls` is a list of `{name, url}` per compose service. Domain conflicts answer
  409 with `conflicts` unless `force_domain_override = true`; show the conflict list.
- 422 "You need to provide at least one of environment_name or environment_uuid."
- A service creates sub-applications and sub-databases with their own uuids. Expose them as
  a computed list (name, uuid, type) so users can attach env vars and domains.
- Delete is async with the same query options as applications.

## Tests

- Acceptance: a small custom compose service (e.g. one `nginx` container) and one small
  template. Templates change between Coolify versions: pin the template name used in tests in
  one place, and check it when the target version changes.
- Emulator: the `type`/`docker_compose_raw` rule, the 409 domain conflict, the base64 rule.
