# Team: facts for agents

`internal/team` holds `coolify_team` (the settings of the token's team) and the `coolify_team` and
`coolify_team_members` data sources.

Also for this package:
- "Settings (notifications, team, instance email)" in
  [`internal/common/AGENTS.md`](../common/AGENTS.md).
- "Lookups" in [`internal/server/AGENTS.md`](../server/AGENTS.md).

## Team

- `PATCH /team` takes `is_build_server_fallback_enabled` (v4.5) and `scan_images_on_new_servers`
  (v4.7, `required_without` the other; [TeamController.php#L263-L297](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/TeamController.php#L263)).
- `scan_images_on_new_servers` only presets the "Scan images" choice of the create-server forms in
  the UI ([SetsImageScanning.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Livewire/Server/New/Concerns/SetsImageScanning.php)):
  `POST /servers` ignores it, so the acceptance tests may turn it on.
- `/teams`, `/teams/{id}` and `/teams/{id}/members` show only the token's team; the API cannot
  create a team or a token of another team, so no test reads another team. The root team (id 0)
  always has the root user (id 0).
