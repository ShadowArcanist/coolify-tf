# Private keys: facts for agents

`internal/privatekey` holds `coolify_private_key` and its data source.

## Private keys

- Routes: `POST /security/keys` (`write`), `GET`/`PATCH /security/keys/{uuid}` (`read`/`write`),
  `DELETE` (`delete`)
  ([routes/api.php#L127-L132](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L127-L132)).
- Create: `name` 3-255 characters (a sent `null` fails, a missing name gets a random one),
  `description` like projects (missing: "Created by Coolify via API"), `private_key` required
  ([SecurityController.php#L191-L210](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L191-L210)).
  Create has no allowed-fields check. A key that does not start with `-----BEGIN` is
  base64-decoded ([#L212-L217](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L212-L217)).
- Invalid keys answer 422 with only a `message`: not loadable, not OpenSSH/PEM (PuTTY), DSA,
  RSA under 2048 bits ([PrivateKey.php#L155-L186](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L155-L186)).
  A key that the team already has: 422 "Private key already exists." on create
  ([SecurityController.php#L224-L230](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L224-L230)),
  "This private key already exists." (with `errors.private_key`) on update and on two parallel
  creates, which both pass the controller's check
  ([PrivateKey.php#L68-L88](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L68-L88)).
- Update accepts only `name`, `description`, `private_key` and touches only the keys sent; a
  new key keeps the uuid, so servers that use it keep it
  ([SecurityController.php#L314-L352](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L314-L352)).
- Coolify stores the key trimmed with one final newline (`formatPrivateKey`) and returns it
  only to tokens with `read:sensitive`
  ([SecurityController.php#L15-L28](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L15-L28)),
  so the provider never reads `private_key` back. It offers `private_key_wo` (write-only, never
  in the state) with `private_key_wo_version`; a changed fingerprint clears `private_key` and the
  version in the state, so the next apply sends the key again. Every new secret attribute gets
  the same pair (`<name>_wo`, `<name>_wo_version`). GET adds `public_key` (OpenSSH with an empty
  comment, so a trailing space; the provider trims it) and `fingerprint` (sha256, base64
  without padding, the same as `ssh.FingerprintSHA256` without `SHA256:`)
  ([PrivateKey.php#L235-L244](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L235-L244),
  [#L415-L425](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L415-L425)).
- `is_git_related` (read only, computed): the GitHub App manifest flow creates its key with
  `true` ([Webhook/Github.php#L758](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Webhook/Github.php#L758)),
  and the Coolify UI can change it
  ([PrivateKey/Show.php#L85](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Livewire/Security/PrivateKey/Show.php#L85)).
  The UI does not offer these keys for servers
  ([PrivateKey.php#L141-L148](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L141-L148)).
  The API cannot set it.
- Delete answers 422 "Private Key is in use and cannot be deleted." while a server, an
  application, a git app or an S3 storage uses the key
  ([SecurityController.php#L443-L448](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/SecurityController.php#L443-L448),
  [PrivateKey.php#L394-L402](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Models/PrivateKey.php#L394-L402)).
