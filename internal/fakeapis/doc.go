// Package fakeapis is a small fake of the cloud and Cloudflare APIs that Coolify calls: Hetzner,
// DigitalOcean, Vultr, Hostinger and Cloudflare. CI runs it next to a throwaway Coolify
// (.github/scripts/fake-apis.sh): Coolify reaches it at the real host names (compose extra_hosts)
// over TLS with a CA that only that Coolify trusts. So the acceptance tests of cloud tokens, cloud
// servers, integration tokens and DNS records run without a real account, without buying anything
// and without a secret.
//
// It answers only the calls that Coolify makes (the design and the source lines are in
// internal/cloudserver/AGENTS.md and internal/integration/AGENTS.md), in the shapes of the clouds'
// public API documentation. A new machine becomes a real server when a pool server is free: a
// container with sshd and the Docker CLI on the coolify network. The fake writes the SSH keys that
// Coolify sent into that server's authorized_keys and, after a short start, reports the machine
// running with the server's address, so Coolify can validate it over SSH. A deleted machine gives its
// server back to the pool with an empty authorized_keys.
//
// The fakes prove Coolify and the provider, not the real clouds: a change of a cloud's API is not
// seen here.
package fakeapis
