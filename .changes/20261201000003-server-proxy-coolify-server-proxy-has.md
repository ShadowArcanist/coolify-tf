---
type: feature
---
**Server proxy:** `coolify_server_proxy` has `configuration`: the raw `docker-compose.yml` of the proxy. Coolify writes it to the server, and the proxy uses it at its next restart (`coolify_restart_proxy`). Needs the `deploy` permission and a validated server; read back only with `read:sensitive`
