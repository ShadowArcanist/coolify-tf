# DNS records: facts for agents

`internal/dns` holds `coolify_application_dns`, `coolify_service_dns` and the `coolify_dns_zone`
data source.

Also for this package:
- "Integration tokens and DNS" in [`internal/integration/AGENTS.md`](../integration/AGENTS.md).

## No `delete_record` option

The release (`DELETE .../dns/{hostname}`) takes `delete_record` (query, `$request->boolean('delete_record',
true)`, v4.6.0 and v4.7.10: [DnsController.php#L426](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Controllers/Api/DnsController.php#L426);
v4.5.3 has no DNS API). `false` makes Coolify forget the record and keep it at Cloudflare
([ManagedDnsRecordCleanup.php#L336-L339](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Services/Dns/ManagedDnsRecordCleanup.php#L336-L339)).
The resources do not offer it, because it cannot keep a record in a Terraform run:
- The release answers 422 while the parent uses the hostname
  ([ResourceDnsRecords.php#L128-L132](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Services/Dns/ResourceDnsRecords.php#L128-L132)).
  Terraform destroys the record resource before it updates or deletes the parent (it depends on
  the parent), so Delete always sees the hostname in use and only warns.
- Then Coolify releases the record itself, always with delete: a removed domain queues
  `ReleaseRemovedDnsHostnamesJob` (`releaseHostname()` with the default `true`,
  [ReleaseRemovedDnsHostnamesJob.php#L47](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Jobs/ReleaseRemovedDnsHostnamesJob.php#L47)),
  a deleted parent `releaseResource()` with `true`
  ([ManagedDnsRecordCleanup.php#L136](https://github.com/coollabsio/coolify/blob/v4.7.10/app/Services/Dns/ManagedDnsRecordCleanup.php#L136)).
- When the parent no longer uses the hostname, Read already removes the record from the state.

The provider sends the release only in a short window (the domain removed outside Terraform after
the refresh, before Coolify's job). A record that must stay needs a Coolify option on the domain
change or the parent delete.
