# Environment variables: facts for agents

`internal/env` holds the environment variable resources of applications, databases and services and
the shared variables of teams, projects, environments and servers.

## Environment variables

- One implementation serves all 7 resources (`internal/env`): an `envKind` names the
  parents, the list path, whether the variable is shared (integer `id`) or a resource variable
  (`uuid`), and whether it has the application flags.
- Resource variables (`/applications|databases|services/{uuid}/envs`): create answers `{uuid}`,
  409 when the key exists; update is `PATCH` on the list and finds the variable by `key` (and
  `is_preview` for applications), so a new key means a new variable; delete by uuid. Only
  applications have `is_preview`, `is_runtime`, `is_buildtime`
  ([ApplicationsController.php#L4661](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L4661)).
- Shared variables (`/team/envs`, `/projects/{uuid}/envs`,
  `/projects/{uuid}/environments/{env}/envs`, `/servers/{uuid}/envs`): create answers `{id}`;
  update and delete at `.../envs/{id}`; the key can change (409 when taken); a shared variable
  without a value gets 500 (the column is not nullable), so the provider requires `value` or
  `value_wo` for them
  ([SharedEnvironmentVariablesController.php#L167](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SharedEnvironmentVariablesController.php#L167)).
  In `routes/api.php` the `/projects/{uuid}/envs` routes come before `/projects/{uuid}/{env}`.
- No GET of one variable: Read lists and finds the uuid or id. Values are never returned to
  tokens without `read:sensitive` (and never after `is_shown_once`, which cannot be undone), so
  the provider keeps `value` from the state and offers `value_wo`.
- Key: trimmed, `^[A-Za-z_][A-Za-z0-9_.]*$`, max 255. The spec lacks `comment` (and
  `is_runtime`, `is_buildtime` for applications): `client.SpecMissingFields`.
