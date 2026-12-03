# Secret managers: facts for agents

`internal/secretmanager` holds the secret manager links of applications, services and databases and
their key data sources.

## Secret managers

- `internal/secretmanager`: `coolify_{application,service,database}_secret_manager` and the data
  sources `coolify_<kind>_secret_manager_keys`. Routes `GET/PATCH/DELETE /{applications|services|databases}/{uuid}/secret-manager`,
  `GET .../keys` (needs **`write`**), `POST .../references` and `.../import`
  ([routes/api.php#L276-L283](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L276-L283)).
- PATCH is an upsert (`updateOrCreate`) that replaces token and settings, allows only
  `integration_token_uuid` and `settings`, and does **not** contact the secret manager. Settings
  per provider: Doppler `dp.sa.` project + config, Doppler `dp.st.` none (others are dropped and
  stored as null), Infisical project_id + environment (+ secret_path), Vault mount + path. An
  unknown token or one without the `secrets` capability answers 404. Create GETs first and refuses
  an existing link (import it instead), and uses `available_tokens` to refuse settings of the
  wrong provider, because Coolify drops them silently.
- DELETE answers 404 "The resource has no secret manager source." without a link; `{vault.*}`
  env vars stay and fail the next deploy. A token cannot be deleted while links exist (409).
- `keys` returns only names, sorted; each read calls the secret manager and writes an audit entry.
  `references` (one `KEY={{vault.KEY}}` env var) is left out: the env var resources do the same
  declaratively. `import` is the action `coolify_import_secret_manager_keys`
  (`internal/actions/AGENTS.md`). Tests need a real secret manager: `COOLIFY_TEST_SECRET_MANAGER_*`.
