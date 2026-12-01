# Server settings: facts for agents

`internal/serversetting` holds the settings resources of a server (Docker cleanup, log drains,
Sentinel, image scanning, Cloudflare Tunnel, proxy).

## Server settings

- `internal/serversetting`: `coolify_server_docker_cleanup`, `_log_drain`, `_sentinel`,
  `_image_scanning`, `_cloudflare_tunnel`, `_proxy` (separate resources, decided with the user).
  `GET` (`read`) and `PATCH` (`write`) on `/servers/{uuid}/<setting>` ([routes/api.php#L178-L217](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L178-L217));
  `log-drains` and `sentinel` PATCH also need **`deploy`** (those tests skip unless
  `COOLIFY_TEST_DEPLOY=1`; `_noDeploy` tests prove the 403 in CI). Run, enable/disable, proxy
  configuration (PUT) and restart are actions.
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
- `docker_cleanup_frequency`: the model's accessor stores and returns the cron of a name
  (`hourly`, `@weekly`, ...; [ServerSetting.php#L532-L542](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/ServerSetting.php#L532)).
