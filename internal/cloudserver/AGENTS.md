# Cloud servers: facts for agents

`internal/cloudserver` holds the servers that Coolify buys at a cloud and the catalogs of the clouds
as data sources.

## Cloud servers

- `internal/cloudserver`: `coolify_{hetzner,digitalocean,vultr,hostinger}_server` (one implementation,
  a `cloudKind` per cloud) and 19 catalog data sources (`coolify_hetzner_locations`, ...). Routes
  `POST /servers/{hetzner,vultr,digitalocean,hostinger}` and the catalogs `GET /<cloud>/<list>`
  ([routes/api.php#L228-L253](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L228-L253)); afterwards a normal server
  (`GET/PATCH/DELETE /servers/{uuid}`).
- Create **buys a machine** with the cloud token (201 `{uuid, <machine id>, ip}`; 502 when the cloud
  refuses; Hostinger 202 without uuid while an order waits for payment). `deploy` is needed for
  `cloud_init_script`, extra SSH key ids, Hostinger's post-install script and `instant_validate`
  (which defaults to whether the token has `deploy`). The create takes no description, role or
  proxy: the provider PATCHes them right after, and a failure after the machine exists is a
  **warning, not an error** (an error would taint the server and buy a second machine).
- PATCH cannot change the cloud token, and a new token value replaces the `coolify_cloud_token`:
  `cloud_token_uuid` therefore changes only the state (no replace cascade). Machine fields
  replace, except right after an import. GET returns the token only as an integer id.
- DELETE `?delete_from_provider=true` (default here, needs `deploy`) deletes the machine for
  Hetzner, DigitalOcean and Vultr; Hostinger cannot be cancelled through Coolify (422), so the
  provider only removes it from Coolify and warns. DO, Vultr and Hostinger store the placeholder IP
  `1.2.3.4` until the cloud has one: `ip` is null then. The DO/Vultr/Hostinger creates wait for the
  IP inside the request: the client gives them 5 minutes (`slowRequestTimeout`), other requests 60 s.
- Tests: server tests buy machines and skip unless `COOLIFY_TEST_CLOUD_PROVIDER`,
  `COOLIFY_TEST_CLOUD_TOKEN` and `COOLIFY_TEST_CLOUD_SERVERS=1` are set; catalog tests need only
  the cloud token. CI runs all of them against the fake clouds (`COOLIFY_TEST_FAKE_CLOUDS=1`,
  `acctest.FakeClouds`): `CloudTarget` then takes the token for every cloud, Hostinger server
  tests run (otherwise they always skip: no cancel), and the catalog tests check the exact values
  of `fakeapis.Catalogs`. The server tests run in the group `full`; there a new machine is a real
  pool server and `_basic` waits until Coolify validated it (`is_reachable` and `is_usable`). Pool
  servers use the runner's Docker: their validation sees the localhost server's `coolify-proxy`
  (it starts one only when none runs) and may restart `coolify-sentinel`.
- `_options` buys one machine per cloud with `instant_validate = false` and the cloud's create
  options (Hetzner backups, firewall 2001, network 3001; DigitalOcean `monitoring = false`;
  Hostinger backups and post-install script 501): the emulator twin checks the create body, the
  acceptance test the fake's `GET /state` `machine_list` (`COOLIFY_TEST_FAKE_APIS_URL`, required with
  the fake clouds). Coolify asks Hetzner for backups in a separate `enable_backup` action after the
  create and ignores its failure ([HetznerController.php#L1014-L1020](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/HetznerController.php#L1014-L1020));
  Hostinger gets `enable_backups` and `post_install_script_id` in `setup`
  ([HostingerController.php#L224-L236](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/HostingerController.php#L224-L236)).
  Each machine of a test takes a pool server until Coolify deletes it; Hostinger machines keep theirs.

## Machine delete and the cloud token

Coolify deletes the machine in a background job (`DeleteServer`) that looks up the cloud token
only when it runs; without the token it gives up silently and the machine stays at the cloud. A
cloud server delete with `delete_from_provider` calls `client.NoteCloudServerDelete`, and the
`coolify_cloud_token` delete waits `client.CloudDeleteWait` (30 s) after it. Reported as a Coolify
bug in `docs-src/internal/plan/12-provider-and-tooling.md`.
