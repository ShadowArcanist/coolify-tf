# Cloud tokens and cloud-init scripts: facts for agents

`internal/cloud` holds `coolify_cloud_token`, `coolify_cloud_init_script` and their data sources.

## Cloud tokens and cloud-init scripts

- `internal/cloud`. Routes `GET/POST /cloud-tokens`, `GET/PATCH/DELETE /cloud-tokens/{uuid}`,
  `POST .../validate` (an action), the same for `/cloud-init-scripts` without validate
  ([routes/api.php#L141-L152](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L141-L152)). Team admins and owners only.
- Creating a cloud token **calls the cloud's API** with it (400 "Invalid <provider> token…",
  [CloudProviderTokensController.php#L35-L72](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/CloudProviderTokensController.php#L35-L72)): the
  acceptance tests skip unless `COOLIFY_TEST_CLOUD_PROVIDER` and `COOLIFY_TEST_CLOUD_TOKEN` are
  set; CI sets them for the fake clouds of `internal/fakeapis` (hetzner, `fake-cloud-token`), which
  answer 401 to any other token, as `_validation` needs. Update accepts only `name`, so a new token replaces the cloud token. The attribute is
  `cloud_provider` (`provider` is reserved in Terraform). The token is hidden without
  `read:sensitive`. Delete answers 400 while servers use the token.
- Cloud-init `script` must start with `#!` or be YAML that Symfony parses (422,
  [ValidCloudInitYaml.php](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Rules/ValidCloudInitYaml.php)); it is encrypted and hidden like a
  secret, and TrimStrings trims it: the provider keeps it from state (Sensitive, `script_wo` pair).
