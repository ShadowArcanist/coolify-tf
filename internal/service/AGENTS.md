# Services: facts for agents

`internal/service` holds `coolify_service`, the container settings `coolify_service_application` and
`coolify_service_database`, and the service data sources.

Also for this package:
- "Databases and services: the whole API (2026-12-01)" in
  [`internal/database/AGENTS.md`](../database/AGENTS.md).
- "Data sources of applications, databases, services" in
  [`internal/application/AGENTS.md`](../application/AGENTS.md).
- "Server registries, additional destinations, service containers" in
  [`internal/server/AGENTS.md`](../server/AGENTS.md).

## Services

- Routes: `POST /services`, `GET`/`PATCH`/`DELETE /services/{uuid}`
  ([ServicesController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php):
  create [#L426](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L426),
  get [#L882](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L882),
  update [#L1232](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1232),
  delete [#L1071](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L1071)).
- Create takes `type` (a one-click template; Coolify resolves aliases) or `docker_compose_raw`
  (base64), not both (422). An unknown template: 404 "Invalid service type." with
  `valid_service_types`. The type cannot change later (no update field).
- GET hides `docker_compose_raw` (and `docker_compose`) without `read:sensitive`, returns
  `service_type`, and lists the containers as `applications` (with `fqdn`) and `databases`.
  The provider keeps `type` and `docker_compose` from the state; after an import neither is
  known, and the configured one is not a change of source (`typeChanges`).
- `urls` is a list of `{name, url}` for the containers (applyServiceUrls,
  [#L180](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServicesController.php#L180)):
  the same domain normalization as applications, 409 on a domain conflict without
  `force_domain_override`. A container that is not sent keeps its URLs; templates with
  `SERVICE_FQDN_*` get a generated URL.
- `instant_deploy` needs `deploy`. Delete queues `DeleteResourceJob` ("Service deletion request
  queued.") and GET answers 404 at once.
