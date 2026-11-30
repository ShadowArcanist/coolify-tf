# 01 `coolify_project_environment` (next)

An environment in a project (`production`, `staging`, ...). Applications, databases and
services are created in an environment (`environment_uuid` or `environment_name` in their
create requests), so this comes before them. No server is needed: CI can test it today.

## API (v4.7.10)

| Operation | Route | Ability | Controller |
|---|---|---|---|
| list | `GET /projects/{uuid}/environments` | read | [ProjectController.php#L526](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L526) |
| create | `POST /projects/{uuid}/environments` | write | [#L609](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L609) |
| get | `GET /projects/{uuid}/{environment_name_or_uuid}` | read | [#L146](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L146) |
| update | `PATCH /projects/{uuid}/environments/{environment_name_or_uuid}` | write | [#L738](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L738) |
| delete | `DELETE /projects/{uuid}/environments/{environment_name_or_uuid}` | delete | [#L867](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ProjectController.php#L867) |

Routes: [routes/api.php#L108-L121](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L108-L121).
Note the GET path: `/projects/{uuid}/{env}`, not `/projects/{uuid}/environments/{env}`.

## Behavior to handle

- **Create accepts only `name`** (`$allowedFields = ['name']`). There is no `description` on
  create. To set a description, Create must send a PATCH after the POST. Save the uuid in the
  state before that PATCH (same rule as the read-back).
- **Update accepts `name` and `description`**, touches only the keys sent, answers 200 with
  `{uuid, name, description}`.
- **The name is changed on save**: `Environment::customizeName()` lowercases it, trims it and
  replaces `/` with `-` ([Environment.php#L182-L185](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Environment.php#L182-L185)).
  `name = "Staging"` would come back as `staging` and fail the apply with "inconsistent
  result". Add a validator: lowercase only, no `/` (plus `trimmed()` and the name rules).
- **Duplicate names**: 409 "Environment with this name already exists." The check compares
  the raw request name before `customizeName()`, so `Staging` passes the check and can create
  a second `staging` **(verify on Postgres)**. The lowercase validator prevents this.
- **Lookup by name first, then uuid**: every `{environment_name_or_uuid}` route tries
  `whereName` before `whereUuid`. Always call the routes with the uuid. An environment named
  like another environment's uuid is a theoretical clash; ignore it.
- **GET is heavy**: `environment_details` loads all applications, databases and services of
  the environment (with their settings) into the answer. Decode only `uuid`, `name`,
  `description`. The list route returns only `id, name, uuid` (no description), so Read must
  use the GET.
- **Delete**: 400 "Environment has resources, so it cannot be deleted." while any application,
  database (any of the 9 types) or service is in it ([Environment.php#L82-L95](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Environment.php#L82-L95)).
  Deleting an environment also deletes its shared environment variables (model `deleting` hook).
- **The `production` environment** exists in every new project (Project model hook). A user
  who wants to manage it must import it, not create it (create answers 409).
- `description`: nullable, `HasSafeStringAttribute` strips tags, same rules as projects.

## Schema proposal

| Attribute | Kind | Notes |
|---|---|---|
| `uuid` | computed | UseStateForUnknown |
| `project_uuid` | required | **RequiresReplace**: an environment cannot move to another project |
| `name` | required | lowercase, no `/`, `trimmed()`, 3-255 characters (`nameRules()`) |
| `description` | optional | `LengthAtLeast(1)`, `trimmed()`; null clears it (PATCH with null) |

Import ID: `<project_uuid>/<environment_uuid>` (the routes need both). Parse it in
`ImportState` and give a clear error for a wrong format.

## Tests

- `_basic`, `_update` (rename + description, same uuid), `_replace` (`checkRequiresReplace(t, s, "project_uuid")`
  plus a step that changes the project and expects `DestroyBeforeCreate`), `_import`,
  `_disappears`, `_validation` (uppercase name, `/` in name, `""` description), `_readBackFails`.
- The test config needs a `coolify_project` in the same config.
- Emulator: add `/projects/{uuid}/environments` routes and `/projects/{uuid}/{env}`, with the
  `customizeName()` behavior and the 409. The emulator's project GET already returns a
  `production` environment; keep the two in one store so they stay consistent.
