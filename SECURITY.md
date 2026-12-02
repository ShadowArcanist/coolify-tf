# Security Policy

## Supported versions

The provider is not published yet. After the first release, only the newest release gets
security fixes.

## Report a vulnerability

Do not open a public issue. Report the vulnerability privately with GitHub: open the **Security**
tab of this repository and click **Report a vulnerability**.

Include:

- a description of the vulnerability and its impact
- the steps to reproduce it, with the provider version, the Coolify version and the Terraform or
  OpenTofu version

## Scope

In scope:

- the provider sends the API token to a host other than the `endpoint`, or over plain HTTP to a
  remote host without `allow_insecure`
- the provider writes a token or another secret to its output, its errors, its logs
  (`TF_LOG`), the plan, or the state when the configuration keeps it out (`*_wo` attributes)
- the provider follows a redirect, or skips the check of the endpoint's TLS certificate
- a release archive does not match its checksum, signature or attestation

Out of scope:

- vulnerabilities in Coolify itself. Report them to the
  [Coolify project](https://github.com/coollabsio/coolify/security/policy).
- what a valid API token already allows
- secrets in the Terraform state that the configuration puts there (a plain attribute instead of
  its `*_wo` form): protect the state as Terraform's documentation says
