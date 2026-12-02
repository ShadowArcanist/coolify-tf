---
type: feature
---
**Database backups:** `coolify_database_backup` has `delete_s3`: with `true`, a destroy also
deletes the backup files of the schedule from its S3 storages. The default `false` keeps them,
as before.
