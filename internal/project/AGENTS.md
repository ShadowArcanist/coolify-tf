# Projects: facts for agents

`internal/project` holds `coolify_project`, `coolify_project_environment`, their data sources and
the `coolify_resources` data source.

Also for this package:
- "Lookups" in [`internal/server/AGENTS.md`](../server/AGENTS.md).

## Projects

- Create and update accept only `name` and `description`
  ([ProjectController.php#L242](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L242),
  [#L356](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L356)).
  Update touches only the keys sent (`$request->only(...)`), `description: null` clears it.
- `name`: required on create, 3-255 characters, `ValidationPatterns::NAME_PATTERN`;
  `description`: nullable, max 255, `DESCRIPTION_PATTERN`
  ([ValidationPatterns.php#L15-L20](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L15-L20),
  [#L510-L546](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L510-L546)).
- Every new project gets a `production` environment
  ([Project.php#L64-L76](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Project.php#L64-L76));
  GET returns it under `environments`
  ([ProjectController.php#L103](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L103)).
  The provider models them as `coolify_project_environment`.
- Delete needs the `delete` ability
  ([routes/api.php#L125](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L125)).
  It answers 400 "Project has resources, so it cannot be deleted." while applications,
  databases or services exist
  ([ProjectController.php#L474-L476](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L474-L476),
  [Project.php#L163](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Project.php#L163)).

## Project environments

- Routes: `POST /projects/{uuid}/environments` (`write`), `GET /projects/{uuid}/{env}` (`read`,
  without `/environments`!), `PATCH`/`DELETE /projects/{uuid}/environments/{env}`
  (`write`/`delete`) ([routes/api.php#L108-L121](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L108-L121)).
  `{env}` is a name or a uuid, and the name is tried first: always send the uuid.
- Create accepts only `name` ([ProjectController.php#L609](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L609));
  the provider sets the description with a PATCH after the POST. Update accepts `name` and
  `description` and answers 200 ([#L738](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L738)).
- Coolify stores the name in lower case with `-` for `/`
  ([Environment.php#L182-L185](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Environment.php#L182-L185)),
  so the provider refuses other names at plan time.
- 409 "Environment with this name already exists." (also for `production`, which every
  project has). The check compares the name as sent, before the lower-casing.
- GET loads every application, database and service of the environment
  ([#L146](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L146));
  the client decodes only `uuid`, `name`, `description`. The project is in the answer only as
  a numeric id, so `project_uuid` comes from the state.
- Delete answers 400 "Environment has resources, so it cannot be deleted." while any
  application, database or service is in it, and deletes its shared variables
  ([Environment.php#L50-L95](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Environment.php#L50-L95)).
