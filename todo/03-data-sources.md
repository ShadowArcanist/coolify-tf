# 03 Data sources (lookups)

Users need data sources to use objects that exist outside
their configuration: the localhost server, the default destination, a project made in the
UI, a GitHub App. Without them, users copy uuids from the UI into the configuration.

## Done (2026-11-30)

`coolify_project`, `coolify_project_environment`, `coolify_private_key`, `coolify_server`
(`name = "localhost"` finds the Coolify host) and `coolify_server_destination` (by `uuid`, or
`server_uuid` + `network`, e.g. `coolify`). Rules and test cases are in AGENTS.md.

## Still open, with applications ([04](04-applications.md))

| Data source | API | Lookup |
|---|---|---|
| `coolify_github_app` | `GET /github-apps` | by `name` or `app_id` |
| `coolify_gitea_app` | `GET /gitea-apps` | list only: the API cannot create Gitea apps |

## Priority 2

| Data source | API |
|---|---|
| `coolify_servers`, `coolify_projects`, `coolify_private_keys` (lists) | the list routes |
| `coolify_team` | `GET /team` (the token's team), `GET /team/members` |
| `coolify_version` | `GET /version` (useful to check the target version in a configuration) |
| `coolify_s3_storage`, `coolify_tags`, `coolify_gitlab_app` | their list routes |
| `coolify_dns_zones` | `GET /dns/zones` |
| `coolify_resources` | `GET /resources` (everything in the team) |
| Cloud catalogs for cloud servers | `GET /hetzner/*`, `/digitalocean/*`, `/vultr/*`, `/hostinger/*`: only when cloud server resources exist |

The devkit counts 52 GET operations without create/delete as data source candidates; most
are logs, executions or detail lists that nobody needs in Terraform. Add one only when a
resource or a real use case needs it.

## Rules

- **Name lookups**: list, filter by exact name, then error on 0 matches ("no server named
  X") and on more than 1 ("2 servers named X; use uuid"). Names are not unique in Coolify.
- `uuid` and `name` are mutually exclusive (`ExactlyOneOf` config validator).
- **Pagination**: the list routes of servers, projects, private keys and destinations return
  all rows (checked at v4.7.10). Check each new list route.
- Never return secrets in a data source unless the user asks for one by attribute name, and
  mark them `Sensitive`.
- Tests: emulator tests for 0, 1 and 2 matches; acceptance tests that read objects created in
  the same configuration (and the localhost server, which every instance has).
- A data source has no contract checks of the resource kind; the devkit does not show its tests
  yet ([12](12-provider-and-tooling.md)).
