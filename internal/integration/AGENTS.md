# Integration tokens: facts for agents

`internal/integration` holds `coolify_integration_token`: tokens of a DNS provider or a secret
manager; the DNS records in `internal/dns` use them.

## Integration tokens and DNS

- `internal/integration` (`coolify_integration_token`) and `internal/dns` (`coolify_application_dns`,
  `coolify_service_dns`, data source `coolify_dns_zone`). Routes `GET/POST /security/integration-tokens`,
  `GET/PATCH/DELETE .../{uuid}`, `POST .../sync-zones` (an action), `GET /dns/zones`; records
  `GET/POST /applications|services/{uuid}/dns`, `POST .../dns/replace`, `DELETE .../dns/{hostname}`
  ([routes/api.php#L133-L139](https://github.com/coollabsio/coolify/blob/v4.7.10/routes/api.php#L133-L139)). No `deploy` gate; tokens need a team admin.
- Coolify **checks every new token with the provider** (Cloudflare, Doppler, Infisical, Vault: 400
  refused, 502 unreachable, [IntegrationTokenValidator.php#L12-L31](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Services/IntegrationTokenValidator.php#L12-L31))
  and creates records at Cloudflare: the acceptance tests skip unless `COOLIFY_TEST_CLOUDFLARE_TOKEN`
  and `COOLIFY_TEST_CLOUDFLARE_ZONE` are set. CI sets them for the fake Cloudflare of
  `internal/fakeapis` (zone `example.com`, from v4.6); `COOLIFY_TEST_DNS_ADDRESSES` are
  documentation addresses that CI sets as the instance's `public_ipv4`/`public_ipv6`.
  `_validation` sends an unknown token and gets the fake's 401 (Coolify's 400).
- The attribute `type` is Coolify's `provider` (reserved in Terraform). GET returns only `uuid, name,
  provider, capabilities` (+ Cloudflare flags): the token and the metadata (`base_url`, `client_id`,
  `namespace`, `timeout`) come from the state. A changed connection setting needs the token again
  (422 otherwise): the provider sends it. Delete answers 409 while records or secret managers use
  the token; Coolify releases records of a deleted parent in a background job, so Delete retries
  the 409 for up to 2 minutes.
- Records: the hostname is lower-cased without a final dot and must be a host of the parent's
  domains; the address must be a public address of the server (localhost takes them from the
  instance settings). Create answers 201 `{record}`; a different existing record at Cloudflare
  answers 409 with `conflict` — `POST .../dns/replace` overwrites it, which the provider does only
  with `replace_existing_record = true` or for a record Coolify already manages. Release answers
  422 while the parent still uses the hostname: Delete then only drops the state (with a warning).
  Import ID `<parent_uuid>/<hostname>[/<address>]`.
