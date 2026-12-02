# Server settings: facts for agents

`internal/serversetting` holds the settings resources of a server (Docker cleanup, log drains,
Sentinel, image scanning, Cloudflare Tunnel, proxy).

## Server settings

- `internal/serversetting`: `coolify_server_docker_cleanup`, `_log_drain`, `_sentinel`,
  `_image_scanning`, `_cloudflare_tunnel`, `_proxy` (separate resources, decided with the user).
  `GET` (`read`) and `PATCH` (`write`) on `/servers/{uuid}/<setting>` ([routes/api.php#L178-L217](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L178-L217));
  `log-drains` and `sentinel` PATCH also need **`deploy`** (those tests skip unless
  `COOLIFY_TEST_DEPLOY=1`; `_noDeploy` tests prove the 403 in CI). Run and restart are actions; the proxy
  configuration (PUT) is `configuration` of `coolify_server_proxy`; Cloudflare Tunnel enable/disable is
  the PATCH (see below).
- Each PATCH has an allowed-fields check and answers 200 with the GET shape. Create GETs and PATCHes
  only configured values that differ; Update PATCHes only changed values (every log-drain PATCH
  restarts the drain, image scanning pulls the scanner). Delete removes the state only.
- Docker cleanup: `validate_cron_expression`, a named frequency is stored as its cron (the state
  keeps the configured form); turning on `delete_unused_volumes` needs `deploy`. Sentinel cannot be
  enabled through the API (`is_sentinel_enabled` is read-only). Cloudflare Tunnel is only a flag;
  localhost answers 422; turning it off sets the server `ip` back to `ip_previous` (drift on
  `coolify_server`). Proxy: `redirect_url` goes through the DNS check; resolver `none` or null is
  returned as null; `proxy_type` stays in `coolify_server`.
- Secrets (log drain keys and custom config, sentinel token, MaxMind key) are hidden without
  `read:sensitive`: kept from state, with `_wo` pairs. Tests use a server at
  `COOLIFY_TEST_SSH_HOST` that is never validated, so Coolify runs nothing on it, except Sentinel:
  a change of a Sentinel setting restarts Sentinel when `is_sentinel_enabled` (the default) also on
  a server that was never validated ([ServerSetting.php#L307-L338](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/ServerSetting.php#L307),
  `StartSentinel` checks nothing), which on the CI runner replaces the localhost server's
  Sentinel. The Sentinel tests use a server at `192.0.2.12`, which Coolify never reaches.
- `logdrain_custom_config` and `_parser` go through `ValidFluentBitConfig`: no `lua`, `wasm`,
  `exec`, `exec_wasi`, `file` plugins, no `@INCLUDE` (only `@SET`), no `plugins_file`; the parser only
  `[PARSER]`/`[MULTILINE_PARSER]`; since v4.7.7 the config also needs `[INPUT]` with `Name forward`
  ([ValidFluentBitConfig.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Rules/ValidFluentBitConfig.php)).
  422 "The logdrain custom config is not allowed: line N ...".
- Proxy `configuration` (decided with the user 2026-12-02): the proxy's `docker-compose.yml`. Same route
  and code at v4.5.0 to v4.7.10, so no gate. `PUT /servers/{uuid}/proxy/configuration` (`write` route,
  the controller also needs **`deploy`**: 403 "Missing required permissions: deploy. Coolify applies the
  proxy configuration ...", checked first), only field `configuration` (required string); base64 is
  decoded (non-UTF-8: 422), so the provider always sends base64 and Coolify keeps it byte for byte
  (plain text would be trimmed); blank: 422 "The configuration field is required."; not functional
  server: 400 "Server is not functional."; then `SaveProxyConfiguration` refuses invalid YAML, invalid
  ports and (not Swarm) a `traefik`/`caddy` service whose `container_name` is not `coolify-proxy` (422,
  nothing saved), stores it in `proxy.last_saved_proxy_configuration` and writes
  `<proxyPath>/docker-compose.yml` over SSH (old file to `backups/`, 10 kept). It does **not** restart
  the proxy: the next start uses it (`coolify_restart_proxy`). Answer: the GET payload + `message`
  ([ServerProxyController.php#L339-L419](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServerProxyController.php#L339),
  [SaveProxyConfiguration.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Actions/Proxy/SaveProxyConfiguration.php)).
  GET returns `configuration` (the stored one, null before the first proxy start) only with
  `read:sensitive` and a team admin ([#L52-L72](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServerProxyController.php#L52)).
  So the attribute is Optional + Computed + Sensitive with `UseStateForUnknown` (not set: Coolify's own
  configuration stays), read back when GET has it, else kept from state; sent alone after the PATCH,
  only when it differs. Coolify itself rewrites it: a proxy type change clears it
  ([Server.php#L2906](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/Server.php#L2906)),
  the next start makes a default when it lacks the service of the proxy type
  ([GetProxyConfiguration.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Actions/Proxy/GetProxyConfiguration.php)),
  and traffic analytics and the legacy dashboard fix edit it. Tests: `_configuration` (proof, every
  permission) adds a YAML comment to the localhost server's stored configuration, checks GET and the
  file (a container of the `coolify` image reads `/data/coolify/proxy`), refuses a wrong
  `container_name`, restores the original (also in `t.Cleanup`) and never restarts the proxy;
  `_notFunctional` (deploy) and `_noDeploy` use the never-validated test server.
- Cloudflare Tunnel enable/disable (`POST .../cloudflare-tunnel/enable|disable`, `write`) do what the
  PATCH of `is_cloudflare_tunnel` does: set the flag, and disable sets `ip` back to `ip_previous`; no body,
  nothing runs on the server (no cloudflared, token or SSH domain: only the UI's automated setup does
  that), localhost answers 422 the same; they only add a `message`
  ([ServerCloudflareTunnelController.php#L103-L262](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ServerCloudflareTunnelController.php#L103)).
  The resource keeps the PATCH and covers both operations.
- `docker_cleanup_frequency`: the model's accessor stores and returns the cron of a name
  (`hourly`, `@weekly`, ...; [ServerSetting.php#L532-L542](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/ServerSetting.php#L532)).
