# Database backups: facts for agents

`internal/databasebackup` holds `coolify_database_backup`, a scheduled backup of a database.

## Database backups

- `internal/databasebackup`: `coolify_database_backup`. Routes `GET/POST /databases/{uuid}/backups`,
  `PATCH/DELETE .../backups/{scheduled_backup_uuid}` ([routes/api.php#L366-L374](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L366-L374)).
  No GET of one backup: Read lists (items have `s3_storage_uuid` and `s3_storage_uuids`, primary
  first). Create answers 201 `{uuid, message}`, update 200 `{message}`: both read back from the list.
- Same allowed fields for create and update ([DatabasesController.php#L1107](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L1107)). Unlike
  scheduled tasks, `enabled` needs **no** `deploy`; only `backup_now` does (an action). Tests use
  the frequency `0 0 1 1 *` so no backup runs in CI. `frequency` uses `validate_cron_expression`.
- Only PostgreSQL, MySQL, MariaDB, MongoDB, ClickHouse and SQLite: Redis, KeyDB and Dragonfly answer
  422 "Scheduled backups are not supported for this database type.".
- Create defaults `enabled=true`, `save_s3=false`; an empty `databases_to_backup` becomes the
  type's database name. `databases_to_backup` goes through `validateDatabasesBackupInput`
  (`common.DatabasesToBackup()`). S3 rules: `s3_storage_uuid` must be in `s3_storage_uuids`,
  `save_s3` needs a storage, `disable_local_backup` needs `save_s3` (provider `ValidateConfig`);
  the provider always sends both storage fields.
- Delete answers 200 and deletes the executions and local files. `delete_s3` (query,
  `$request->boolean('delete_s3', false)`, the same in v4.5.3, v4.6.0 and v4.7.10:
  [DatabasesController.php#L3096](https://github.com/coollabsio/coolify/blob/v4.5.3/app/Http/Controllers/Api/DatabasesController.php#L3096),
  [#L3083](https://github.com/coollabsio/coolify/blob/v4.6.0/app/Http/Controllers/Api/DatabasesController.php#L3083),
  [#L3097-L3113](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DatabasesController.php#L3097-L3113))
  also deletes each execution's uploaded copies (`HasS3Replicas::deleteS3Copies`); a copy whose S3
  storage is gone throws, and Coolify answers 500 "Failed to delete backup." and keeps the backup.
  The attribute `delete_s3` (default false, not stored in Coolify) is sent only when true; a change
  of only `delete_s3` changes only the state (no PATCH). No backup runs in the tests, so there are
  no copies: the emulator keeps the value it read (`DatabaseBackupDeleteS3`) for `_deleteS3`.
  Deleting an S3 storage removes it from backups (drift).
