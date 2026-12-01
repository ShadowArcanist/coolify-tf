# S3 storages: facts for agents

`internal/s3storage` holds `coolify_s3_storage` and its data source: the backup storages of a team.

## S3 storages

- One API for four types: `s3`, `sftp`, `ftps`, `webdav`
  ([BackupStorageType.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Enums/BackupStorageType.php)); allowed fields per type
  ([S3StoragesController.php#L44-L51](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/S3StoragesController.php#L44-L51)).
  `coolify_s3_storage` has a `type` (RequiresReplace: update cannot change it) and copies the
  per-type rules in `ValidateConfig`. Create needs a team admin.
- Create and update do **not** connect to the storage (only `POST .../validate` does, an action),
  but the endpoint goes through `SafeWebhookUrl`: a DNS lookup that refuses private and local
  addresses unless allowlisted ([SafeWebhookUrl.php#L89-L158](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Rules/SafeWebhookUrl.php#L89-L158)).
  So tests use public host names that nobody connects to, and CI needs outbound DNS; a MinIO
  container on a private IP would be refused.
- Create answers 201 `{uuid}`, update 200 `{uuid}` and changes only sent fields; the provider
  sends the endpoint only when it changed. `use_path_style_endpoint` defaults from the endpoint
  (false for aliyuncs.com, myqcloud.com, volces.com, bytepluses.com). Non-S3 types store bucket
  null and region `us-east-1`. `key` and `secret` are hidden without `read:sensitive`: kept from
  state, with `_wo` pairs. A changed sftp host clears the host key and sets `is_usable=false`.
- Delete always answers 200: Coolify moves backup schedules to another storage or turns off
  their S3 upload ([S3Storage.php#L168-L212](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/S3Storage.php#L168-L212)).
