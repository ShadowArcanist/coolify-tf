# Versions and releases (team only)

How the provider gets a version and a release. It follows the release process of the
[Coolify CLI](https://github.com/coollabsio/coolify-cli).
Before the first release, do the one-time setup at the end of this page.

## Version numbers

- The provider has its own [semantic version](https://semver.org), not the version of Coolify.
  `CHANGELOG.md` says which Coolify versions each provider version supports.
- **The first release is 0.1.0** (decided 2026-12-02).
- The README, `examples/provider/provider.tf` and the guides show `version = "~> 0.1.0"`. Before
  1.0.0 a minor release can break, so change them at each new minor release
  (`git grep -n '~> 0\.'`).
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

1. On an up-to-date `main` with a clean tree, run `scripts/release.sh 0.1.0`. It:
   - writes the change files into a dated section of `CHANGELOG.md` and removes them;
   - makes the commit `chore(release): set the version to 0.1.0` and the signed tag `v0.1.0`;
   - shows the commit and asks to push both. Say no to look at it first; the script prints how
     to undo it.
2. The pushed tag starts the `Release` workflow (`.github/workflows/release.yaml`), which:
   - refuses a tag that is not a release version, that is not on `main` (a pre-release may be on
     a version branch, see below), or that has no dated section in `CHANGELOG.md`;
   - waits for the CI run of the commit on `main`, which the same push started. When it
     passes, the release does not run CI again; else it runs every check of the `CI` workflow;
   - builds the archives with GoReleaser for every platform that the Terraform Registry
     serves, signs the checksum file with the GPG key of the `release` environment, and
     publishes the GitHub release with the changelog section as its text;
   - adds build provenance attestations for the archives and the checksum file.
3. The Terraform Registry and the OpenTofu Registry read the new GitHub release on their own.
   Check that the version shows there, and install it with `terraform init -upgrade`.

A release is never changed after it is published. A mistake gets a new version.

### A pre-release of a version branch

When testers need the provider for a coming Coolify version, run `scripts/release.sh` on an
up-to-date version branch with a pre-release version: `scripts/release.sh 0.2.0-beta.1` on
`v4.8.x`. Take the next minor (or major) version after the last release of `main`.

- The script refuses a version without `-alpha.N`, `-beta.N` or `-rc.N` there. It makes only the
  signed tag on the newest commit: no commit, and the change files stay, so the release of
  `main` after the merge has them all.
- The `Release` workflow accepts the tag because it is on a version branch. It waits for the CI
  run of that commit on the branch, and the text of the release is a line that names the branch,
  then the change files of the branch.
- The release is a GitHub pre-release: it never becomes "latest", and Terraform installs it only
  when a configuration names that exact version (`version = "0.2.0-beta.1"`).

The CI job "Release build (snapshot)" runs the same GoReleaser and configuration on every push
(signed with a throwaway key, nothing published) and checks the files that the Registry reads.
So a broken release configuration fails on `main`, not at a tag. The `release` job uses the
`release` environment, so you can require an approval in the repository settings.

## Branches

The branches follow [Coolify's](https://github.com/coollabsio/coolify/blob/main/RELEASE.md) and
the [Coolify CLI's](https://github.com/coollabsio/coolify-cli).

| Branch | Takes | Releases |
|---|---|---|
| `main` | everything for the Coolify versions that are out (v4.7 and older) | releases with `scripts/release.sh` |
| `v4.8.x` | the resources and changes for the coming Coolify v4.8 | pre-releases by hand, for testers |

A version branch is `vN.M.x` for a coming minor version of Coolify, or `vN.x` for a coming
major version.

- **Work for the Coolify versions that are out goes to `main`.** Do not commit a fix to a
  version branch that `main` needs too: commit it to `main`, and the merge forward brings it to
  the version branches.
- **Work for a coming Coolify version goes to its branch:** v4.8 to `v4.8.x`. Use change files
  there as on `main`.
- **Merge forward:** each push merges forward through the branches, oldest Coolify version
  first: `main` into `v4.8.x`, then `v4.8.x` into the next one (the `Merge forward` workflow,
  `.github/workflows/merge-forward.yaml`). Then it starts CI on each branch that it changed.
  You do nothing, unless a merge has a conflict: the workflow then opens a pull request from
  `chore/merge-<from>-into-<branch>`. Resolve the conflicts there, and merge it with a merge
  commit, never a squash, or the next merge conflicts again.
- **No merge back:** a version branch is never merged into `main` while its Coolify is not
  released.
- **CI** runs on every push to a version branch, with the same checks as on `main`. When the
  branch needs the coming Coolify version, add it to the acceptance matrix of `ci.yaml` on
  that branch.
- **Pre-releases by hand, no automatic builds:** the Terraform Registry lists every GitHub
  release as a version, so the provider has no build of each commit as the CLI has (decided
  2026-12-02). See [A pre-release of a version branch](#a-pre-release-of-a-version-branch).

### When the Coolify of a version branch is released

1. Merge the branch (`v4.8.x`) into `main` with a merge commit, never a squash.
2. Follow "Move to a new Coolify version" in [coolify-versions.md](coolify-versions.md) on `main`.
3. Release from `main`: the change files of the branch go into that release.
4. Delete the branch. The next branches have its work already, through the merge forward.

To start the branch for another coming version (`v4.9.x`, `v5.x`), push it from the branch
before it (`main`, or the newest version branch below it). The merge forward and CI find every
version branch; they need no change.

## One-time setup (at the move to coollabsio)

Nothing is published before the provider moves to the coollabsio organization. The address
is already `registry.terraform.io/coollabsio/coolify` (`main.go`), and the Go module is
`github.com/coollabsio/terraform-provider-coolify`, so states and configurations need no change after
the move.

1. **The repository.** The Terraform Registry publishes a provider from a public GitHub
   repository named `terraform-provider-<name>`, under the namespace of its owner: push `main`
   and the version branches to a new `coollabsio/terraform-provider-coolify`. Do not transfer the
   test repository: a transfer also brings its issues, pull requests and Actions logs, which
   nobody reviewed for the public. Then change the links that name the old repository
   (`git grep ShadowArcanist`, for example the security link in `.github/ISSUE_TEMPLATE/config.yml`),
   and the remote of each clone
   (`git remote set-url origin git@github.com:coollabsio/terraform-provider-coolify.git`;
   `scripts/release.sh` pushes to `origin`).
2. **The `release` environment** (Settings > Environments) with the secrets `GPG_PRIVATE_KEY`
   (the private key, ASCII-armored) and `PASSPHRASE`. Allow only the tags `v*` (no branch), and
   add required reviewers. Secrets do not move with a repository: add them in the new one.
3. **The GPG key: RSA, 4096 bits.** The Terraform Registry requires a GPG signature of every
   release and takes RSA or DSA keys, not ECC (ed25519). Keyless signing (Sigstore) is not
   accepted there, because `terraform init` checks only GPG; the release has keyless build
   provenance attestations on top. Upload the public key to the Registry namespace (User
   Settings > Signing Keys).

   ```sh
   gpg --full-generate-key                       # RSA and RSA, 4096 bits, a passphrase
   gpg --armor --export-secret-keys <KEY_ID>     # GPG_PRIVATE_KEY
   gpg --armor --export <KEY_ID>                 # the public key for the Registry
   ```

4. **Rulesets:** for `main` and the version branches (`v*.x`), block force pushes and deletion;
   for the tags `v*`, only admins create them, and nobody updates or deletes them. Do not
   require pull requests or signed commits on the branches: the team and `scripts/release.sh`
   push to `main`, and the merge forward pushes merge commits of `github-actions[bot]`.
5. **Repository settings:**
   - turn on private vulnerability reporting (`SECURITY.md` relies on it);
   - stop pull requests from outside the team (`CONTRIBUTING.md`), and under Actions > General
     require approval for the workflows of all outside contributors (a fork pull request runs
     the acceptance jobs);
   - under Actions > General, allow GitHub Actions to create pull requests: the merge forward
     opens one on a conflict. The organization must allow this setting, and its list of allowed
     actions must have every action in `.github/workflows/actions.lock`;
   - create the label `🔍 Triage` (the issue forms set it; labels do not move with the code);
   - turn off the wiki and projects; allow merge commits (the conflict pull requests of the
     merge forward need them); set the description, the website and the topics (`terraform`,
     `terraform-provider`, `coolify`, `opentofu`).
6. **The first release.** Before it:
   - remove "not published yet" from README.md (`git grep -n 'not published'`);
   - check that the link to the Terraform docs on coolify.io in README.md works (step 8);
   - check the guides in the Registry's doc preview: their links to other guides are relative
     (`troubleshooting.md#token-permissions`).

   Then run `scripts/release.sh 0.1.0`, and add the provider in the Terraform Registry (Publish >
   Provider; an owner of the coollabsio organization must first give the Registry's GitHub app
   access to the organization). The Registry reads every later release on its own.
7. **The OpenTofu Registry:** submit the provider once with the "Submit new provider" issue form
   of `github.com/opentofu/registry`, and the GPG public key with its provider key form (check
   the current process). OpenTofu reads `coollabsio/coolify` only from there, and checks the
   signature only with a submitted key. Pulumi reads from it by default.
8. **The Coolify docs:** merge the Terraform section (generated from `docs/`) and remove "not
   published yet" from its OpenTofu page.
