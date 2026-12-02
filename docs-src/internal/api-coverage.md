# API coverage (team only)

The provider covers every operation of the Coolify v4.7.10 API: a resource, data source or action
uses it, or it is left out on purpose for a reason below. The devkit counts this per operation
(its Operations page; the reasons are in its `spec/ignore.json`, which links here).

## Rules

- A Terraform apply must be safe to run again. A resource never deploys, restarts or stops as a
  side effect of create, update or delete, unless the user set an attribute for it.
- An operation that does something once is a Terraform action (`internal/actions`), not a
  resource: deploy, start, stop, restart, the validations, and run now.
- Everything that deploys needs the `deploy` token permission: the action says so, and a 403
  gives Coolify's message.

## Left out on purpose

| Operations | Why |
|---|---|
| Clone (applications, databases, services), migrate (applications, databases, services), rollback (and the list of rollback images), server transfer (check, migrate, complete, status), database import (create, upload, status) | One-time operations with side effects. Users run them in the Coolify UI. |
| Preview deployments (create, list, get, delete, update domains, logs) | They come and go with pull requests, so they are not Terraform state. |
| Logs (applications, databases, services, service containers) | Logs are not Terraform state. |
| Deployments (list, list by application, get), cancel a deployment | Deployment history, not state. `coolify_deploy` reads a deployment only to wait for it. A cancel is a one-time operation. |
| Executions (database backups, scheduled tasks, Docker cleanup), delete a backup execution | Run history, not state. |
| Vulnerabilities (applications, databases, services, the list) | Image scan results change with each scan, so they are not state. No data source is planned. |
| Audit events | A read-only log. |
| Add a secret manager reference | It adds one env var that points to a secret; the env var resources do the same (`internal/secretmanager`). |
| Check a registry login again | `coolify_server_registry` logs in when it is created, and a failed login shows there (decided 2026-12-02). |
| Reset the SSH host key of a server | A one-time operation with side effects. Users run it in the Coolify UI (decided 2026-12-02). |
| Disable the API, enable or disable MCP | Instance switches: disabling the API would cut off the provider itself. |
| Health check, version | Read by the devkit and by the provider's version check, not by a resource. |

Before you add one of these, change the decision here and in the devkit's `spec/ignore.json`.
