# 09 Operations that are not resources

**Done (2026-12-01):** 14 Terraform actions in `internal/actions` (deploy with `wait`, start, stop,
restart, the validations and the run-now operations). Facts in `internal/actions/AGENTS.md` "Actions". The rest of
this file is the plan as written before.

The API has about 74 operations that do something once instead of managing an object:
deploy, start, stop, restart, clone, rollback, validate, run a backup, run a cleanup, logs,
imports, server transfers. The devkit counts 57 of them as missing.

Terraform manages state, so most of these do not belong in resources. Terraform 1.14 added
**actions** (`action` blocks, run with `terraform apply -invoke=...` or from a resource's
`lifecycle.action_trigger`), and terraform-plugin-framework v1.19 supports them (the
`action` package). The provider requires Terraform >= 1.14, so actions are available.

## Proposal (decide with the user)

| Operation | Proposal |
|---|---|
| Deploy an application / service / database (`POST /deploy`, `POST /<kind>/{uuid}/start`) | Action `coolify_deploy` (by uuid or tag). Users trigger it after config changes with `action_trigger`. Needs the `deploy` token ability. Optional `wait` with polling of `GET /deployments/{uuid}` and a timeout. |
| Restart / stop / start | Actions `coolify_restart`, `coolify_stop`, `coolify_start`. |
| `instant_deploy` on create | An attribute of the resource, off by default (see 04-06). |
| Validate a server, S3 storage, cloud token | An action, or an attribute that validates on create (`instant_validate`). |
| Run a backup / docker cleanup / scheduled task now | Actions. Low priority. |
| Clone, rollback, migrate, server transfer, database import | Out of scope for now: one-time operations with side effects; users run them in the UI. |
| Logs, executions, rollback images, deployments list | Out of scope; maybe data sources later. |
| `POST /disable` (API), `/mcp/enable`, `/mcp/disable` | Never: they would cut off the provider itself. |

## Rules

- Never deploy, restart or stop as a side effect of create/update/delete unless the user
  set an attribute for it. A Terraform apply must be safe to run.
- Everything that deploys needs the `deploy` token ability: document it on the action and
  give a clear error on 403 "Missing required permissions: deploy".
- CI has no `deploy` ability today ([10](10-ci-test-infrastructure.md)). Actions need either
  a second token with `deploy` in CI or emulator tests only.
