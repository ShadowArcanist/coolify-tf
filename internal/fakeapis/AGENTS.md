# Fake cloud and Cloudflare APIs: facts for agents

`internal/fakeapis` fakes the APIs that Coolify calls for cloud tokens, cloud servers and
Cloudflare, for the acceptance tests in CI (`.github/scripts/fake-apis.sh`, root `AGENTS.md` "CI
and releases"). It is not the emulator: the emulator copies Coolify, this package copies the clouds
as Coolify uses them.

- Only the calls of Coolify's `app/Services/{Hetzner,DigitalOcean,Vultr,Hostinger}Service.php`,
  `CloudProviderTokensController::validateProviderToken`, `CloudflareTokenValidator` and
  `Services/Dns/CloudflareDnsProvider.php` (the same at v4.5.3, v4.6.0 and v4.7.10). Answer shapes
  follow the clouds' public docs; they are not verified against the real APIs. Keep them small.
- Routing by Host; Bearer must be the fake's token (401 in the cloud's error shape otherwise).
  Lists are one page (Hetzner `next_page: null`, DO empty `links`, Vultr `meta.links.next: ""`,
  Cloudflare `total_pages: 1`).
- `Catalogs` (keyed by Coolify's route `/<cloud>/<list>`) is shared with the emulator: Coolify
  passes these objects through unchanged, so `TestAcc<Cloud>Catalogs_basic` checks exact values
  with the fakes. Do not add deprecated or unavailable items (Coolify drops them).
- Machines: Hetzner shows the address in the create answer; DO, Vultr and Hostinger only from the
  first GET (Coolify's `waitForPublicIp`). Status is starting (`initializing`, `new`, `pending`,
  `installing`) for `-boot` (5 s), then `running`/`active`. With a free pool server the machine
  has its IP and the keys that Coolify sent in its `authorized_keys` (Hetzner/DO key ids, MD5
  fingerprints as phpseclib shows them; Vultr `sshkey_id`; Hostinger `setup.public_key` and
  `public-keys/attach`); a delete empties the file and frees the server. Without one it gets a
  198.51.100.N address and never runs (`unplaced` in `/state`). Coolify never deletes a Hostinger
  machine.
- Cloudflare: one zone; records filtered by exact lower-case `name` and `type`; Coolify's
  ownership comment is kept.
- Admin `GET /state` (plain HTTP, port 8080, on the coolify network; the runner reaches it at the
  fake's container address): machines per cloud, records, pool, unplaced, and `machine_list`: each
  machine with what Coolify asked the cloud for (`MachineOptions`: Hetzner backups, firewalls and
  networks, DigitalOcean monitoring, Hostinger backups and post-install script). The cloud server
  tests read it when `COOLIFY_TEST_FAKE_APIS_URL` names it. Unit tests: `fakeapis_test.go` (`httptest`, fake clock, pool in temp
  dirs).
