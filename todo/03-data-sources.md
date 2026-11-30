# 03 Data sources (lookups)

The provider has no data sources yet. Users need them to use objects that exist outside
their configuration: the localhost server, the default destination, a project made in the
UI, a GitHub App. Without them, users copy uuids from the UI into the configuration.

## Priority 1 (needed by applications, databases, services)

| Data source | API | Lookup |
|---|---|---|
| `coolify_server` | `GET /servers`, `GET /servers/{uuid}` | by `uuid` or `name`; `name = "localhost"` finds the Coolify host |
| `coolify_server_destinations` | `GET /servers/{server_uuid}/destinations` | all destinations of a server (the default one has network `coolify`) |
| `coolify_project` | `GET /projects`, `GET /projects/{uuid}` | by `uuid` or `name` |
| `coolify_project_environment` | `GET /projects/{uuid}/environments`, `GET /projects/{uuid}/{env}` | by project + `name` (e.g. `production`) |
| `coolify_private_key` | `GET /security/keys`, `GET /security/keys/{uuid}` | by `uuid` or `name`; never expose `private_key` |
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
- **Pagination (verify)**: check in each list controller whether it pages or returns all
  rows. If it pages, the client must follow the pages.
- Never return secrets in a data source unless the user asks for one by attribute name, and
  mark them `Sensitive`.
- Tests: emulator tests for 0, 1 and 2 matches; acceptance tests that read objects created in
  the same configuration (and the localhost server, which every instance has).
- A data source has no contract checks of the resource kind; add tests named
  `TestAcc<Name>DataSource_<case>` and `Test<Name>DataSource_<case>`, and teach the devkit
  these names if it must show them.
