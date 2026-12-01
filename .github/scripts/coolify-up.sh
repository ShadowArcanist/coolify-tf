#!/usr/bin/env bash
# Starts a throwaway Coolify on this machine for the acceptance tests, and prints the API
# endpoint and a token. For CI runners only: it writes /data/coolify and uses sudo.
#
#   .github/scripts/coolify-up.sh <version> <commit> [full]
#
# The same steps as Coolify's scripts/install.sh, but every file comes from the release's
# commit on GitHub (install.sh downloads the compose files from a CDN that always serves the
# newest release). Then it turns the API on and creates a token with the abilities the
# provider documents (read, write, delete), so the tests prove that they are enough. Coolify
# v4.5 has no delete ability: its DELETE routes need write, and deleting an application, database
# or service needs deploy, so for v4.5 the token has read, write and deploy (and the output sets
# COOLIFY_TEST_DEPLOY=1). With "full" the token has every permission (also deploy,
# read:sensitive and write:sensitive) and the output turns on the tests that need them.
#
# Coolify reaches its own host over SSH (the "localhost" server). As install.sh does, the script
# lets the key in /data/coolify/ssh/keys log in as root on this runner. It also makes a second
# key that the server tests use to add this runner as another server.
#
# Coolify calls the fake cloud and Cloudflare APIs of fake-apis.sh at the real host names (started
# before Coolify: the compose override must exist at the first start). In "full" mode the fakes also
# get a pool of real servers for the machines that the cloud server tests buy.
#
# Output (key=value lines, for $GITHUB_ENV): COOLIFY_ENDPOINT, COOLIFY_TOKEN, COOLIFY_TEST_DEPLOY
# (only for v4.5), and for the server
# tests COOLIFY_TEST_SSH_HOST (this runner as the Coolify container reaches it, other than
# host.docker.internal) and COOLIFY_TEST_SSH_KEY (that key, base64 on one line), and the variables
# of the fake APIs (fake-apis.sh configure).
set -euo pipefail

version="${1:?version, e.g. v4.7.10}"
commit="${2:?the full commit of the version}"
mode="${3:-}"
[[ -z "$mode" || "$mode" == full ]] || { echo "unknown mode: $mode" >&2; exit 1; }
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || { echo "not a full commit: $commit" >&2; exit 1; }

base=/data/coolify
source_dir="$base/source"
env_file="$source_dir/.env"
raw="https://raw.githubusercontent.com/coollabsio/coolify/$commit"

sudo mkdir -p "$source_dir" "$base"/{ssh/keys,ssh/mux,applications,databases,services,backups,images,proxy}
for file in docker-compose.yml docker-compose.prod.yml .env.production; do
	sudo curl -fsSL --retry 3 "$raw/$file" -o "$source_dir/$file"
done

# SSH into this runner as root with keys only, for Coolify's servers.
if ! systemctl is-active --quiet ssh; then
	sudo apt-get update -qq >&2
	sudo apt-get install -y -qq openssh-server >&2
fi
# sshd takes the first value it reads, so this file must sort before the image's own files.
printf 'PermitRootLogin prohibit-password\nPubkeyAuthentication yes\n' |
	sudo tee /etc/ssh/sshd_config.d/00-coolify-ci.conf >/dev/null
sudo systemctl restart ssh
sudo install -d -m 700 /root/.ssh
# The runner's authorized_keys can end without a newline: start each key on a new line.
authorize() { sudo sh -c '{ echo; cat "$1"; } >> /root/.ssh/authorized_keys && chmod 600 /root/.ssh/authorized_keys' sh "$1"; }

# The key of the localhost server, as install.sh makes it. Coolify loads it while it starts
# (ProductionSeeder), so it must exist before "docker compose up".
localhost_key="$base/ssh/keys/id.root@host.docker.internal"
sudo ssh-keygen -t ed25519 -a 100 -f "$localhost_key" -q -N "" -C coolify
authorize "$localhost_key.pub"

# The key for the server tests (not given to Coolify here: the tests create it as a
# coolify_private_key).
test_key_dir="$(mktemp -d)"
ssh-keygen -t ed25519 -f "$test_key_dir/id" -q -N "" -C coolify-terraform-tests
authorize "$test_key_dir/id.pub"

# The .env of the release with fresh secrets, as install.sh fills it. Built in a temporary file
# (plain POSIX awk: the runner's awk is mawk), then installed as root.
env_tmp="$(mktemp)"
trap 'rm -rf "$env_tmp" "$env_tmp.new" "$test_key_dir"' EXIT
cp "$source_dir/.env.production" "$env_tmp"
set_env() {
	KEY="$1" VALUE="$2" awk '
		index($0, ENVIRON["KEY"] "=") == 1 { $0 = ENVIRON["KEY"] "=" ENVIRON["VALUE"]; done = 1 }
		{ print }
		END { if (!done) print ENVIRON["KEY"] "=" ENVIRON["VALUE"] }
	' "$env_tmp" >"$env_tmp.new"
	mv "$env_tmp.new" "$env_tmp"
}
set_env APP_ID "$(openssl rand -hex 16)"
set_env APP_KEY "base64:$(openssl rand -base64 32)"
set_env DB_PASSWORD "$(openssl rand -hex 32)"
set_env REDIS_PASSWORD "$(openssl rand -hex 32)"
set_env PUSHER_APP_ID "$(openssl rand -hex 32)"
set_env PUSHER_APP_KEY "$(openssl rand -hex 32)"
set_env PUSHER_APP_SECRET "$(openssl rand -hex 32)"
set_env PUSHER_BACKEND_PORT 6001
set_env AUTOUPDATE false
# The acceptance tests send more than the default 200 requests per minute (config/api.php).
set_env API_RATE_LIMIT 2000
# The tests that prove a refusal (no deploy ability) get many 403s on purpose; 30 failed requests
# a minute (the default) would block the token for 1 to 15 minutes (ThrottleFailedApiRequests,
# since v4.7; older versions ignore the setting).
set_env API_FAILED_REQUEST_RATE_LIMIT 1000
# The root user (RootUserSeeder): the password needs upper and lower case, a digit and a
# symbol, and must not be in a known breach list, so it is random.
# Quoted as install.sh quotes them (dotenv).
set_env ROOT_USERNAME "'acceptance-tests'"
set_env ROOT_USER_EMAIL "'acceptance@example.com'"
set_env ROOT_USER_PASSWORD "'Ci-$(openssl rand -hex 24)-1!'"
sudo install -m 600 "$env_tmp" "$env_file"

# Owned by the user the coolify container runs as, as install.sh does.
sudo chown -R 9999:root "$base"/{source,ssh,images}
sudo chmod -R 700 "$base"/{source,ssh,images}

sudo docker network inspect coolify >/dev/null 2>&1 || sudo docker network create --attachable coolify >/dev/null

# The fake APIs, and in "full" mode the pool servers for the cloud server tests: 14 cover the
# machines that are alive at once plus the Hostinger machines, which Coolify never deletes.
pool_size=0
if [ "$mode" = full ]; then pool_size=14; fi
"$(dirname "$0")/fake-apis.sh" start "$commit" "$pool_size" /data/coolify-ci/fakeapis/compose.yml >&2

echo "Starting Coolify ${version}" >&2
sudo LATEST_IMAGE="${version#v}" docker compose --env-file "$env_file" \
	-f "$source_dir/docker-compose.yml" -f "$source_dir/docker-compose.prod.yml" -f /data/coolify-ci/fakeapis/compose.yml \
	up -d --wait --wait-timeout 600 >&2

case "$mode:$version" in
full:*) abilities='["read", "write", "delete", "deploy", "read:sensitive", "write:sensitive"]' ;;
*:v4.5.*) abilities='["read", "write", "deploy"]' ;;
*) abilities='["read", "write", "delete"]' ;;
esac

# Turn the API on (off by default in production) and create the token. The root team and user
# are seeded while Coolify starts, so try for a while. Before v4.7 the seeder checks the email's
# mail DNS records (RootUserSeeder: email:rfc,dns) and example.com has none, so it skips the
# root user: then create it here, as the seeder would.
# shellcheck disable=SC2016 # PHP code: each $ is PHP's, not the shell's
php='
$team = App\Models\Team::findOrFail(0);
$user = App\Models\User::find(0);
if (! $user) {
    $user = (new App\Models\User)->forceFill(["id" => 0, "name" => "acceptance-tests", "email" => "acceptance@example.com",
        "password" => Illuminate\Support\Facades\Hash::make(Illuminate\Support\Str::random(40))]);
    $user->save();
}
if (! $user->teams()->where("team_id", 0)->exists()) {
    $user->teams()->attach($team, ["role" => "owner"]);
}
App\Models\InstanceSettings::findOrFail(0)->update(["is_api_enabled" => true]);
echo $user->createToken("acceptance-tests", '"$abilities"', null, 0)->plainTextToken, PHP_EOL;
'
token=""
tinker_output=""
for _ in $(seq 1 60); do
	tinker_output="$(sudo docker exec coolify php artisan tinker --execute "$php" 2>&1 || true)"
	token="$(grep -E '^[0-9]+\|' <<<"$tinker_output" | tail -n1 || true)"
	[ -n "$token" ] && break
	sleep 5
done
[ -n "$token" ] || { printf 'Could not create an API token. Last tinker output:\n%s\n' "$tinker_output" >&2; exit 1; }

endpoint="http://localhost:8000/api/v1"
curl -fsS --retry 10 --retry-all-errors --retry-delay 3 -H "Authorization: Bearer $token" "$endpoint/version" >&2
echo >&2

# Prove that Coolify's container reaches this runner over SSH with the test key. (Coolify loads
# the localhost key into its database while it starts and removes the file; sshd's log shows its
# own login.) The test host is the gateway of the coolify network: the same machine, but not the
# address of the localhost server (Coolify refuses two servers with the same IP and port).
test_host="$(sudo docker network inspect coolify -f '{{(index .IPAM.Config 0).Gateway}}')"
sudo docker cp "$test_key_dir/id" coolify:/tmp/test-key
sudo docker exec -u root coolify chmod 600 /tmp/test-key
ssh_check() {
	sudo docker exec -u root coolify ssh -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o BatchMode=yes \
		-o ConnectTimeout=10 -i "$1" "root@$2" true && return
	echo "SSH from Coolify to root@$2 failed. sshd settings and log:" >&2
	sudo sshd -T | grep -iE '^(permitrootlogin|pubkeyauthentication|authorizedkeysfile|strictmodes) ' >&2
	sudo ls -la /etc/ssh/sshd_config.d /root/.ssh >&2
	echo "authorized_keys lines with a coolify key: $(sudo grep -c ' coolify' /root/.ssh/authorized_keys)" >&2
	sudo ssh-keygen -lf /root/.ssh/authorized_keys >&2 || true
	sudo docker exec -u root coolify ssh -vvv -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o BatchMode=yes \
		-o ConnectTimeout=10 -i "$1" "root@$2" true 2>&1 | grep -iE 'identity|offer|key|auth|denied|load' | tail -40 >&2 || true
	sudo journalctl -u ssh --no-pager -n 30 >&2
	return 1
}
ssh_check /tmp/test-key "$test_host"
sudo docker exec -u root coolify rm -f /tmp/test-key
echo "Coolify's container reaches this runner over SSH at $test_host" >&2

echo "COOLIFY_ENDPOINT=$endpoint"
echo "COOLIFY_TOKEN=$token"
case "$mode:$version" in
full:*) printf 'COOLIFY_TEST_DEPLOY=1\nCOOLIFY_TEST_READ_SENSITIVE=1\nCOOLIFY_TEST_WRITE_SENSITIVE=1\nCOOLIFY_TEST_PROOFS=1\n' ;;
*:v4.5.*) echo "COOLIFY_TEST_DEPLOY=1" ;;
esac
# Each test runs in one group (acctest.Privileged): "full" runs only the tests that need more than
# the documented token, the other groups skip them.
if [ "$mode" = full ]; then echo "COOLIFY_TEST_PRIVILEGED=only"; else echo "COOLIFY_TEST_PRIVILEGED=skip"; fi
echo "COOLIFY_TEST_SSH_HOST=$test_host"
echo "COOLIFY_TEST_SSH_KEY=$(base64 -w0 "$test_key_dir/id")"
"$(dirname "$0")/fake-apis.sh" configure "$version" "$mode"
