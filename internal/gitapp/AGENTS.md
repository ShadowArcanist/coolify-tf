# Git apps: facts for agents

`internal/gitapp` holds the GitHub and GitLab app resources, the GitHub, GitLab and Gitea app data
sources and the GitHub repository and branch lookups.

Also for this package:
- "Lookups" in [`internal/server/AGENTS.md`](../server/AGENTS.md).

## Git apps

- `internal/gitapp`: `coolify_github_app`, `coolify_gitlab_app` and data sources for GitHub,
  GitLab and Gitea apps (Gitea is list-only in the API). Routes `GET/POST /github-apps`,
  `PATCH/DELETE /github-apps/{id}` (same for `/gitlab-apps`), only `GET /gitea-apps`
  ([routes/api.php#L336-L348](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L336-L348)). The id is an **integer**: it is the
  import ID. No GET of one app: Read lists.
- Lists return the team's apps plus system-wide apps of all teams. A fresh Coolify has "Public
  GitHub" and "Public GitLab" (id 0, `is_public`, [ProductionSeeder.php#L63-L83](https://github.com/coollabsio/coolify/blob/v4.7.10/database/seeders/ProductionSeeder.php#L63-L83)):
  Read refuses an `is_public` app, so Terraform never imports and deletes them.
- Secrets are hidden without `read:sensitive` (GitHub `client_secret`, `webhook_secret`; GitLab
  `client_secret`, `webhook_token`); the private key shows only as `private_key_id`. Secrets and
  `private_key_uuid` come from the state, with `_wo` pairs.
- GitHub create requires `webhook_secret` too (the spec does not say so) and answers 201 with the
  app; it never calls GitHub. A missing `api_url` is derived from `html_url`
  ([github.php#L116-L142](https://github.com/coollabsio/coolify/blob/v4.7.10/bootstrap/helpers/github.php#L116-L142)); update does the same when
  `html_url` changes without `api_url`. Update uses `$request->only()` (other fields are ignored)
  and answers 200 `{message, data}`. `is_system_wide` needs a root-team admin.
- GitHub delete answers 409 while applications use the app, and its deleting hook **deletes the
  private key** when nothing else uses it ([GithubApp.php#L94-L123](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/GithubApp.php#L94-L123)):
  a replaced or tainted app then fails once with 404 "Private key not found…"; the next apply
  creates the key again.
- GitLab create needs only `name` and `html_url`; trailing `/` is removed from the URLs, `api_url`
  defaults to `<html_url>/api/v4`, a missing `webhook_token` becomes a random one. Update: null
  clears the optional fields.
- URLs go through the DNS check of `SafeWebhookUrl`: GitHub allows private networks on
  self-hosted Coolify (`forGitSource()`), GitLab `html_url`/`api_url` do not.
