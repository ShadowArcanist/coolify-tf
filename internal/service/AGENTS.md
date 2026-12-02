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

## Service applications: noindex_domains

Coolify v4.5.3, v4.6.0 and v4.7.10 have the same controller, action and trait for it, so no
version check.

- `PATCH /services/{uuid}/applications/{app_uuid}` takes `noindex_domains`:
  `sometimes|array|nullable`, each item `string`
  ([ServiceApplicationsController.php#L332-L352](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServiceApplicationsController.php#L332-L352)).
  `null` clears it like `[]`
  ([UpdateServiceApplicationFromApi.php#L67-L70](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Actions/Service/UpdateServiceApplicationFromApi.php#L67-L70)).
- Stored as a JSON array (cast `array`,
  [ServiceApplication.php#L69](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/ServiceApplication.php#L69));
  GET returns it: `null` until it is set once, then a list (maybe `[]`). The provider maps `null`
  to null and `[]` to an empty set.
- `setNoindexDomains` lower-cases scheme and host, removes the port, and keeps only the domains
  of the container's `fqdn`, without an error
  ([HasNoindexDomains.php#L35-L44](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Traits/HasNoindexDomains.php#L35-L44)).
  The provider refuses other forms at plan time (`common.DomainPattern`) and fails the apply
  when Coolify dropped a configured domain (`checkNoindex`), because the URLs belong to
  `coolify_service.urls` and cannot be checked at plan time.
- When the `fqdn` changes (also through `urls` of `PATCH /services/{uuid}`), the saving hook
  drops the flags of the old URLs
  ([ServiceApplication.php#L83-L91](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/ServiceApplication.php#L83-L91)).
  `noindex_domains` is Optional + Computed, so a flag that Coolify dropped this way is no drift
  unless it is configured. It owns only the flags, never the URLs: `url` is never sent.
