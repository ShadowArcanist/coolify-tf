# Versions and releases (team only)

How the provider gets a version and a release. It follows the release process of the Coolify CLI.
The setup in GitHub and the Registry before the first release is in
[`plan/11-release.md`](plan/11-release.md).

## Version numbers

- The provider has its own [semantic version](https://semver.org), not the version of Coolify.
  `CHANGELOG.md` says which Coolify versions each provider version supports.
- Before 1.0.0 a release can break a configuration. Each such change has a line under
  `BREAKING CHANGES:` in `CHANGELOG.md`. From 1.0.0 on, only a new major version can.
- **Pre-releases:** `-alpha.N` for test releases, `-beta.N` before the first release of a
  version, `-rc.N` for a release candidate (`0.1.0-beta.1`, `1.0.0-rc.1`). GitHub marks them as
  pre-releases, and they never become "latest". Terraform and OpenTofu install a pre-release
  only when the configuration names that exact version, so users of `~> 0.2` never get one.

## Change files

Each change that a user notices has a change file in `.changes/`, in the same commit as the
change. `CHANGELOG.md` gets the entries only at a release, so branches never conflict in it.

```sh
scripts/change.sh feature server-proxy "**Server proxy:** \`coolify_server_proxy\` has ..."
scripts/change.sh --notes    # the entries of the next release
```

The type is the section: `note` (NOTES), `breaking` (BREAKING CHANGES), `feature` (FEATURES),
or `fix` (BUG FIXES). Write the text for a user, and wrap it at 95 columns. A new resource is
`feature` with the text ``**New Resource:** `coolify_<name>` ``. CI checks every change file on
each push (the job "Release build (snapshot)").

## How to release

1. On an up-to-date `main` with a clean tree, run `scripts/release.sh 0.1.0-beta.1`. It:
   - writes the change files into a dated section of `CHANGELOG.md` and removes them;
   - makes the commit `chore(release): set the version to 0.1.0-beta.1` and the signed tag
     `v0.1.0-beta.1`;
   - shows the commit and asks to push both. Say no to look at it first; the script prints how
     to undo it.
2. The pushed tag starts the `Release` workflow (`.github/workflows/release.yaml`), which:
   - refuses a tag that is not a release version, that is not on `main`, or that has no dated
     section in `CHANGELOG.md`;
   - waits for the CI run of the commit on `main`, which the same push started. When it
     passes, the release does not run CI again; else it runs every check of the `CI` workflow;
   - builds the archives with GoReleaser for every platform that the Terraform Registry
     serves, signs the checksum file with the GPG key of the `release` environment, and
     publishes the GitHub release with the changelog section as its text;
   - adds build provenance attestations for the archives and the checksum file.
3. The Terraform Registry and the OpenTofu Registry read the new GitHub release on their own.
   Check that the version shows there, and install it with `terraform init -upgrade`.

A release is never changed after it is published. A mistake gets a new version.

The CI job "Release build (snapshot)" runs the same GoReleaser and configuration on every push
(signed with a throwaway key, nothing published) and checks the files that the Registry reads.
So a broken release configuration fails on `main`, not at a tag. The `release` job uses the
`release` environment, so you can require an approval in the repository settings.

## Branches

Releases come only from `main`. Unlike the CLI, the provider has no twice-daily builds of a
`vN.x` branch: the Terraform Registry lists every GitHub release as a version, so automatic
builds would fill the version list. Pre-releases for a coming Coolify version are a proposal in
[`plan/11-release.md`](plan/11-release.md) ("Pre-releases for coming Coolify versions").
