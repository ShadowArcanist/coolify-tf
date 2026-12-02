# 11 First release

`release.yaml` exists but has never run. A release needs setup in GitHub and a decision about
the Registry name. Do this only when the user asks for a release (roadmap: after
applications, databases and env vars work).

## Decided (2026-12-01): no publication before the move to coollabsio

The user tests the provider until it is production ready, then moves it to the coollabsio
organization, which publishes it. No Registry account, no namespace under ShadowArcanist, no
repository rename. The address stays `registry.terraform.io/coollabsio/coolify` (`main.go`), so
test states need no `replace-provider` later; testers use a local build with `dev_overrides`.

## Background: name and owner

- `main.go` serves the provider as `registry.terraform.io/coollabsio/coolify`, the Go module
  is `github.com/coollabsio/coolify-terraform`, and the README says "the official provider".
- The code lives in `github.com/ShadowArcanist/coolify-tf`.
- The Terraform Registry publishes a provider from a public GitHub repository named
  **`terraform-provider-<name>`**, under the namespace of the GitHub user or organization that
  owns it. `coolify-tf` does not match that pattern, and `ShadowArcanist` is not `coollabsio`.

Options: (a) move or mirror the repository to `coollabsio/terraform-provider-coolify` (needs
the Coolify organization), or (b) publish as `ShadowArcanist/coolify` from a repository named
`terraform-provider-coolify`, and change `main.go`, the README and the docs to that address.
Check the current Registry publishing rules before you choose.

## GitHub setup (the user does this; it needs admin rights)

State on 2026-11-30: no environments, no rulesets.

1. **Environment `release`** with the secrets `GPG_PRIVATE_KEY` (ASCII-armored) and
   `PASSPHRASE`. Restrict it to tags `v*` (deployment branch/tag rule) and, if wanted,
   required reviewers.
2. **GPG key**: RSA or DSA as the Registry requires **(verify the current rule)**; upload the
   public key to the Registry namespace.
3. **Ruleset for `main`**: block force pushes and deletion; require the `CI` workflow's
   jobs to pass before a push is accepted only if that does not block direct pushes (the user
   pushes to `main` without pull requests: ask).
4. **Ruleset for tags `v*`**: only admins create them; no update or delete.

## Release steps

1. Change `## 0.1.0 (Unreleased)` in CHANGELOG.md to `## 0.1.0 (<date>)` and commit.
2. Tag the commit on `main`: `git tag -s v0.1.0` (signed), push the tag.
3. `release.yaml` checks that the tag is on `main` and the changelog section is dated, runs
   all tests, builds with GoReleaser, signs the checksums, publishes the GitHub release and
   the build provenance attestation.
4. Add the provider in the Terraform Registry (first time only); later tags are picked up
   automatically.
5. Submit the provider to the OpenTofu Registry (first time only): the "Submit new provider"
   issue form of `github.com/opentofu/registry` **(verify the current process)**. OpenTofu reads
   `coollabsio/coolify` only from there, and Pulumi's `pulumi package add terraform-provider` reads
   from it by default. The Coolify docs page "OpenTofu" says it is not published until then.

## Before the first release, also check

- The examples and docs use the final Registry address.
- `docs/index.md` explains the token abilities (`read`, `write`, `delete`; `deploy` only for
  deploy features).
- A version policy (0.x: breaking changes allowed with a note in CHANGELOG `BREAKING
  CHANGES:`).

## Pre-releases for coming Coolify versions (proposed 2026-12-01, decide at the first release)

The user's idea, like Coolify's own branches, with one change recommended:

- `main` builds the stable releases. They support the released Coolify versions (v4.5 and newer,
  see docs-src/internal/plan/14).
- A branch `release/coolify-<x.y>` (e.g. `release/coolify-4.8`) follows a coming Coolify
  version and builds pre-releases from it: `-alpha.N` while that Coolify is unreleased,
  `-rc.N` while it is a release candidate. When that Coolify is released, the branch merges
  into `main` and the next stable release includes it.
- The provider has **its own** semver, not Coolify's (e.g. provider `v0.3.0-rc.1` for Coolify
  v4.8.0-rc.1). CHANGELOG.md says which Coolify versions each provider version supports.
- Terraform installs a pre-release only when the configuration pins that exact version, so
  users of `~> 0.2` never get one.
- `release.yaml` today accepts only tags on `main` and a dated CHANGELOG section: it must also
  accept a pre-release tag (`v*-alpha.*`, `v*-rc.*`) on a `release/*` branch, and GoReleaser
  must mark it as a pre-release (`prerelease: auto`).

## At the move to coollabsio (added 2026-12-02)

- Change the absolute repository URLs: `.github/ISSUE_TEMPLATE/config.yml` (the security link
  `https://github.com/ShadowArcanist/coolify-tf/security/advisories/new`) and any other link that
  names `ShadowArcanist/coolify-tf` (`git grep coolify-tf`).
- In the repository settings: turn on private vulnerability reporting (SECURITY.md relies on it),
  and stop pull requests from outside the team (CONTRIBUTING.md says they are not accepted).
- The Coolify docs get a Terraform section, generated from `docs/` like the CLI's command
  reference (`scripts/generate-cli-command-reference.mjs` in the Coolify docs repository).

