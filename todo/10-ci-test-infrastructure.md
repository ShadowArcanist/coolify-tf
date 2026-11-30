# 10 CI test infrastructure for servers and deploys

Today the acceptance job starts a throwaway Coolify (`.github/scripts/coolify-up.sh`) with a
token that has `read, write, delete`. That is enough for projects and private keys. Servers,
destinations, applications, databases and services need more.

## Problem 1: no reachable server (solved 2026-11-30)

`coolify-up.sh` now does steps 1, 2 and 4 below; `TestAccServer_validate` proves step 3 for a
created server. Kept for the record.

Coolify manages servers over SSH, also its own host ("localhost" server, id 0, at
`host.docker.internal`). Coolify's `scripts/install.sh` makes this work: it generates
`/data/coolify/ssh/keys/id.root@host.docker.internal`, and adds the public key to the host's
`~/.ssh/authorized_keys` ([install.sh at the pinned commit](https://github.com/coollabsio/coolify/blob/f55221789d0f39a1157de2e4728b5538cb916d33/scripts/install.sh),
lines about `authorized_keys`, around L1060-L1080). `coolify-up.sh` does not do this yet, so
the localhost server in CI is not reachable and not validated.

### Plan

1. In `coolify-up.sh`, do the same as install.sh: generate the key (ed25519, `-C coolify`),
   `chown 9999` it, append the public key to root's `authorized_keys` on the runner.
2. Make sure sshd runs on the runner and accepts root logins with a key **(verify on
   `ubuntu-26.04`: is `openssh-server` installed and started?)**. If not: install/start it in
   the script. Keep `PasswordAuthentication no`.
3. Validate the localhost server once (`POST /servers/{uuid}/validate` with the CI token, or
   tinker), and wait until `settings.is_reachable` and `is_usable` are true **(verify
   field names)**. Then the default destination (network `coolify`) is usable.
4. For `coolify_server` tests, a second "server" can be the same runner with another key:
   the test creates a `coolify_private_key`, the workflow adds its public key to
   `authorized_keys` first. Simplest: the workflow generates a test key pair, adds the public
   key, and passes the private key to the tests in an env var (`COOLIFY_TEST_SSH_KEY`); the
   tests create the server at `host.docker.internal` with it. Note: Coolify refuses a second
   server with the same IP and port (400): use another port (a second sshd on e.g. 2222) or
   the runner's own IP instead of `host.docker.internal`.
5. Show `docker logs coolify` and the server `validation_logs` on failure.

## Problem 2: no `deploy` ability

`instant_deploy`, `force` deletes, registry login, log drains, sentinel and every deploy
action need the `deploy` ability. The CI token proves that `read, write, delete` are enough
for normal use; keep it that way.

### Plan

- Create a second token in `coolify-up.sh` with `["read","write","delete","deploy"]` and
  export it as `COOLIFY_DEPLOY_TOKEN`. Only tests of deploy features use it (a provider
  alias in the test config). Mask it like the first token.

## Problem 3: time

Deploys pull images and build. Keep acceptance tests small: tiny images (`nginx:alpine`,
`redis:alpine`), no builds from source in CI, `timeout-minutes` per job, and run deploy tests
in their own job so a slow deploy does not hide resource failures.

## Problem 4: leftovers

Every acceptance run starts a fresh Coolify, so leftovers cannot pile up in CI. Local runs
against a real instance (devkit) still need `tfacc-` prefixed names and a sweeper later
(`resource.AddTestSweepers`), so a failed run can be cleaned.
