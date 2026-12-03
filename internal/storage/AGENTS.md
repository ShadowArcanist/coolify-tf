# Storages: facts for agents

`internal/storage` holds the storages of applications, databases and services and their backup
schedules.

## Storages

- `internal/storage`: `coolify_{application,database,service}_storage` on one implementation, with
  `type` = `persistent` or `file` like the API. Routes `GET/POST/PATCH /<kind>/{uuid}/storages`,
  `DELETE .../storages/{storage_uuid}` ([routes/api.php#L297-L300](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L297-L300)).
  The list answers `{persistent_storages, file_storages}`; no GET of one storage. Create answers
  201 with the storage; PATCH has no id in the path and finds the storage by `uuid` in the body
  ([ApplicationsController.php#L5749](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/ApplicationsController.php#L5749)). The spec lacks
  `is_host_file` (`client.SpecMissingFields`).
- Create stores a persistent volume as `<parent uuid>-<name>`, update stores the name as sent: the
  provider removes the prefix on Read and adds it on update. A relative `fs_path` is resolved in
  the resource directory (`LocalFileVolume::resolveHostPath`); the state keeps the relative form.
- `deploy` is needed for a mount outside the resource directory and for any `content` (Coolify
  writes the file at once, [RequiresDeployForOutsideHostPaths.php#L18-L42](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/Concerns/RequiresDeployForOutsideHostPaths.php#L18)):
  the content tests skip in CI unless `COOLIFY_TEST_DEPLOY=1`. `content` is hidden without
  `read:sensitive`: kept from state, with a `_wo` pair.
- Every persistent volume of a service is read-only (update and delete answer 422): services take
  only `type = "file"`. Delete answers 422 while a backup schedule exists.
- `coolify_<kind>_storage_backup` ([VolumeBackupsController.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/VolumeBackupsController.php)):
  `PUT .../storages/{storage_uuid}/backups` creates or replaces and resets every field it is not
  sent, so the provider always sends all fields with Coolify's defaults as schema defaults. There
  is **no API to read a schedule**: Read only checks that parent and storage exist; changes made in
  Coolify do not show, and import is not supported. Only persistent volumes and directories can
  have one; `stop_during_backup` needs `deploy`; DELETE also deletes the archives.
