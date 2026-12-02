---
type: note
---
Supports Coolify v4.5.1 to v4.7.10 and refuses older versions. Resources and attributes that a
later Coolify added fail at plan time with the version they need. The API token needs the
`read`, `write` and `delete` permissions (on Coolify v4.5, which has no `delete` permission:
`read`, `write` and `deploy`).
