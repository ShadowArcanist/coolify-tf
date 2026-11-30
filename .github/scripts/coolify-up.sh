#!/usr/bin/env bash
# Starts a throwaway Coolify on this machine for the acceptance tests, and prints the API
# endpoint and a token. For CI runners only: it writes /data/coolify and uses sudo.
#
#   .github/scripts/coolify-up.sh <version> <commit>
#
# The same steps as Coolify's scripts/install.sh, but every file comes from the release's
# commit on GitHub (install.sh downloads the compose files from a CDN that always serves the
# newest release). Then it turns the API on and creates a token with the abilities the
# provider documents (read, write, delete), so the tests prove that they are enough.
# Output (key=value lines, for $GITHUB_ENV): COOLIFY_ENDPOINT, COOLIFY_TOKEN.
set -euo pipefail

version="${1:?version, e.g. v4.7.10}"
commit="${2:?the full commit of the version}"
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || { echo "not a full commit: $commit" >&2; exit 1; }

base=/data/coolify
source_dir="$base/source"
env_file="$source_dir/.env"
raw="https://raw.githubusercontent.com/coollabsio/coolify/$commit"

sudo mkdir -p "$source_dir" "$base"/{ssh/keys,ssh/mux,applications,databases,services,backups,images,proxy}
for file in docker-compose.yml docker-compose.prod.yml .env.production; do
	sudo curl -fsSL --retry 3 "$raw/$file" -o "$source_dir/$file"
done

# The .env of the release with fresh secrets, as install.sh fills it. Built in a temporary file
# (plain POSIX awk: the runner's awk is mawk), then installed as root.
env_tmp="$(mktemp)"
trap 'rm -f "$env_tmp" "$env_tmp.new"' EXIT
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
echo "Starting Coolify ${version}" >&2
sudo LATEST_IMAGE="${version#v}" docker compose --env-file "$env_file" \
	-f "$source_dir/docker-compose.yml" -f "$source_dir/docker-compose.prod.yml" \
	up -d --wait --wait-timeout 600 >&2

# Turn the API on (off by default in production) and create the token. The root user is
# seeded while Coolify starts, so try for a while.
php='
App\Models\InstanceSettings::findOrFail(0)->update(["is_api_enabled" => true]);
echo App\Models\User::findOrFail(0)->createToken("acceptance-tests", ["read", "write", "delete"], null, 0)->plainTextToken, PHP_EOL;
'
token=""
for _ in $(seq 1 60); do
	token="$(sudo docker exec coolify php artisan tinker --execute "$php" 2>/dev/null | grep -E '^[0-9]+\|' | tail -n1 || true)"
	[ -n "$token" ] && break
	sleep 5
done
[ -n "$token" ] || { echo "Could not create an API token" >&2; exit 1; }

endpoint="http://localhost:8000/api/v1"
curl -fsS --retry 10 --retry-all-errors --retry-delay 3 -H "Authorization: Bearer $token" "$endpoint/version" >&2
echo >&2
echo "COOLIFY_ENDPOINT=$endpoint"
echo "COOLIFY_TOKEN=$token"
