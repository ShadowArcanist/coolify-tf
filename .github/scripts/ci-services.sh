#!/usr/bin/env bash
# Starts the outside services that some acceptance tests need, on this runner next to the Coolify
# of coolify-up.sh (run that first), and prints the test variables. Every credential is made here
# (no secret comes in). For CI runners only: it uses sudo and docker.
#
#   .github/scripts/ci-services.sh <service>...
#
# Services (the images are pinned by digest; update the tag and the digest together):
#   registry  A Docker registry with one htpasswd user at localhost:5000. Coolify runs docker login
#             on its localhost server, which is this runner; Docker allows plain http for a registry
#             on a loopback address. For the server registry tests (deploy and read:sensitive: the
#             "full" group).
#   gitea     Gitea on the coolify network (http://coolify-ci-gitea:3000), a user with a private
#             repository with a main branch, and a Gitea app in Coolify (the API cannot create one),
#             connected with an access token of that user. Coolify allows private addresses for git
#             sources on a self-hosted instance. The Gitea API of Coolify needs v4.7.
#   openbao   OpenBao (the Vault API) in dev mode on the coolify network
#             (http://coolify-ci-openbao:8200), KV version 2 at "secret" with a secret at "web", and the
#             host in Coolify's allowed internal targets: Coolify refuses a private Vault address
#             without it. Secret managers need Coolify v4.6.
#
# Output (key=value lines, for $GITHUB_ENV): registry COOLIFY_TEST_REGISTRY, _USERNAME, _PASSWORD;
# gitea COOLIFY_TEST_GITEA_APP, COOLIFY_TEST_GITEA_REPOSITORY; openbao
# COOLIFY_TEST_SECRET_MANAGER_TYPE, _TOKEN, _BASE_URL, _SETTINGS, _KEY. Mask _PASSWORD and _TOKEN.
set -euo pipefail

[ "$#" -gt 0 ] || { echo "usage: $0 registry|gitea|openbao..." >&2; exit 1; }

registry_image="registry:3.1.2@sha256:82f6ff4a7f982960c8aa51617fea3aabc485df6e55cce80d22deb1de36f1bc3c"
gitea_image="gitea/gitea:28.4.0@sha256:aa90e8f00b755b0d665214ab9c14447ea44d3190dbe6b6d0cb46cd9c4f55d309"
openbao_image="openbao/openbao:2.7.2@sha256:5046911075e137e154ce49ab051502f4ec7cf367d484ae4a4dce665d9b90561f"

# wait_for <description> <command>...: runs the command until it succeeds, for up to 2 minutes.
wait_for() {
	local what="$1"
	shift
	for _ in $(seq 1 60); do
		"$@" >/dev/null 2>&1 && return
		sleep 2
	done
	echo "Timed out waiting for $what" >&2
	return 1
}

# coolify_php <marker> <php> [docker exec options]: runs PHP in Coolify (artisan tinker) and fails
# unless the output has a line with the marker. The PHP reads its input from the -e variables.
coolify_php() {
	local marker="$1" php="$2" output
	shift 2
	output="$(sudo docker exec "$@" coolify php artisan tinker --execute "$php" 2>&1 || true)"
	if ! grep -qx "$marker" <<<"$output"; then
		printf 'Coolify did not answer %s. tinker output:\n%s\n' "$marker" "$output" >&2
		return 1
	fi
}

start_registry() {
	local user=coolify-ci password bcrypt
	password="$(openssl rand -hex 24)"
	# The registry takes only bcrypt; PHP of the Coolify container makes it, so no new tool is needed.
	bcrypt="$(sudo docker exec -e "PASSWORD=$password" coolify php -r 'echo password_hash(getenv("PASSWORD"), PASSWORD_BCRYPT);')"
	[[ "$bcrypt" == \$2* ]] || { echo "Could not make the bcrypt hash" >&2; return 1; }
	sudo mkdir -p /data/coolify-ci/registry
	printf '%s:%s\n' "$user" "$bcrypt" | sudo tee /data/coolify-ci/registry/htpasswd >/dev/null
	sudo docker run -d --name coolify-ci-registry --restart unless-stopped -p 127.0.0.1:5000:5000 \
		-v /data/coolify-ci/registry/htpasswd:/auth/htpasswd:ro \
		-e REGISTRY_AUTH=htpasswd -e REGISTRY_AUTH_HTPASSWD_REALM=coolify-ci \
		-e REGISTRY_AUTH_HTPASSWD_PATH=/auth/htpasswd "$registry_image" >/dev/null
	# Up, and the user logs in; without a login it answers 401.
	wait_for "the registry" curl -fsS -u "$user:$password" http://127.0.0.1:5000/v2/
	[ "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:5000/v2/)" = 401 ] ||
		{ echo "The registry does not ask for a login" >&2; return 1; }
	echo "The registry runs at localhost:5000" >&2

	echo "COOLIFY_TEST_REGISTRY=localhost:5000"
	echo "COOLIFY_TEST_REGISTRY_USERNAME=$user"
	echo "COOLIFY_TEST_REGISTRY_PASSWORD=$password"
}

start_gitea() {
	local user=coolify-ci repo=static-site app=coolify-ci-gitea url=http://coolify-ci-gitea:3000
	local api=http://127.0.0.1:3000/api/v1 password token content
	password="Ci-$(openssl rand -hex 16)"
	sudo docker run -d --name coolify-ci-gitea --restart unless-stopped --network coolify -p 127.0.0.1:3000:3000 \
		-e GITEA__security__INSTALL_LOCK=true -e GITEA__database__DB_TYPE=sqlite3 \
		-e GITEA__server__ROOT_URL="$url/" -e GITEA__server__HTTP_PORT=3000 -e GITEA__server__DISABLE_SSH=true \
		-e GITEA__service__DISABLE_REGISTRATION=true -e GITEA__repository__DEFAULT_BRANCH=main \
		"$gitea_image" >/dev/null
	wait_for "Gitea" curl -fsS http://127.0.0.1:3000/api/healthz
	sudo docker exec -u git coolify-ci-gitea gitea admin user create --admin --username "$user" \
		--password "$password" --email coolify-ci@example.com --must-change-password=false >&2

	# The token Coolify uses for the Gitea API and for clones.
	token="$(jq -n '{name: "coolify-ci", scopes: ["read:repository", "read:user"]}' |
		curl -fsS -u "$user:$password" -H 'Content-Type: application/json' -d @- "$api/users/$user/tokens" | jq -r .sha1)"
	[[ -n "$token" && "$token" != null ]] || { echo "Gitea did not create the access token" >&2; return 1; }

	# A private repository (only the token can read it) with a static site on main.
	jq -n --arg name "$repo" '{name: $name, private: true, auto_init: true, default_branch: "main"}' |
		curl -fsS -u "$user:$password" -H 'Content-Type: application/json' -d @- "$api/user/repos" >/dev/null
	content="$(printf '<!doctype html>\n<title>Coolify CI</title>\n<p>Coolify CI</p>\n' | base64 -w0)"
	jq -n --arg content "$content" '{branch: "main", content: $content, message: "Add index.html"}' |
		curl -fsS -u "$user:$password" -H 'Content-Type: application/json' -d @- "$api/repos/$user/$repo/contents/index.html" >/dev/null
	curl -fsS -H "Authorization: token $token" "$api/repos/$user/$repo/branches/main" >/dev/null

	# The Gitea app as Coolify's UI stores it (Livewire Source/Gitea/Create), with the tokens of a
	# finished OAuth connection (Webhook/Gitea::redirect). The OAuth flow needs a browser: the access
	# token is the user's token instead, and expires_at is far ahead, so Coolify never refreshes it
	# (refreshGiteaToken returns early) and never uses the refresh token, which only has to be set
	# (GiteaApp::isConnected). Then Coolify reads the repository, as the API create does.
	# shellcheck disable=SC2016 # PHP code: each $ is PHP's
	coolify_php gitea-ok '
$url = getenv("GITEA_URL");
$app = App\Models\GiteaApp::create([
    "name" => getenv("GITEA_APP"), "html_url" => $url, "api_url" => $url."/api/v1",
    "custom_user" => "git", "custom_port" => 22, "is_system_wide" => false, "organization" => null,
    "webhook_secret" => Illuminate\Support\Str::random(32), "team_id" => 0,
    "access_token" => getenv("GITEA_TOKEN"), "refresh_token" => Illuminate\Support\Str::random(40), "expires_at" => 2147483647,
]);
$repo = giteaApi($app->fresh(), "/repos/".getenv("GITEA_REPOSITORY"))["data"];
echo $repo["full_name"] === getenv("GITEA_REPOSITORY") && $repo["private"] ? "gitea-ok" : "gitea-wrong-repository", PHP_EOL;
' -e "GITEA_URL=$url" -e "GITEA_APP=$app" -e "GITEA_TOKEN=$token" -e "GITEA_REPOSITORY=$user/$repo"
	echo "Gitea runs at $url; Coolify reads $user/$repo with the Gitea app $app" >&2

	echo "COOLIFY_TEST_GITEA_APP=$app"
	echo "COOLIFY_TEST_GITEA_REPOSITORY=$user/$repo"
}

start_openbao() {
	local host=coolify-ci-openbao url=http://coolify-ci-openbao:8200 api=http://127.0.0.1:8200/v1 token secret_file
	token="$(openssl rand -hex 24)"
	secret_file="$(mktemp)"
	# Dev mode: in memory, unsealed, with this root token.
	sudo docker run -d --name coolify-ci-openbao --restart unless-stopped --network coolify -p 127.0.0.1:8200:8200 \
		--cap-add IPC_LOCK -e "BAO_DEV_ROOT_TOKEN_ID=$token" -e BAO_DEV_LISTEN_ADDRESS=0.0.0.0:8200 \
		"$openbao_image" >/dev/null
	wait_for "OpenBao" curl -fsS "$api/sys/health"
	curl -fsS -H "X-Vault-Token: $token" "$api/auth/token/lookup-self" >/dev/null

	# KV version 2 at secret/ (dev mode may have it already).
	if [ "$(curl -fsS -H "X-Vault-Token: $token" "$api/sys/mounts" | jq -r '.data["secret/"].type // empty')" = "" ]; then
		jq -n '{type: "kv", options: {version: "2"}}' |
			curl -fsS -H "X-Vault-Token: $token" -H 'Content-Type: application/json' -d @- "$api/sys/mounts/secret" >/dev/null
	fi
	curl -fsS -H "X-Vault-Token: $token" "$api/sys/mounts" | jq -e '.data["secret/"].options.version == "2"' >/dev/null ||
		{ echo "OpenBao has no KV version 2 at secret/" >&2; return 1; }
	# A new KV mount upgrades itself for a moment before it takes writes: curl tries again.
	jq -n --arg api "$(openssl rand -hex 16)" --arg db "$(openssl rand -hex 16)" '{data: {API_KEY: $api, DB_PASSWORD: $db}}' >"$secret_file"
	curl -fsS --retry 30 --retry-all-errors --retry-delay 2 -H "X-Vault-Token: $token" -H 'Content-Type: application/json' \
		--data-binary "@$secret_file" "$api/secret/data/web" >/dev/null
	rm -f "$secret_file"

	# Allow the host in Coolify (Settings > Advanced > allowed internal targets): Coolify's Vault
	# client refuses private addresses unless the host or address is on this list. Then Coolify
	# checks the token and reads the keys, as the API does.
	# shellcheck disable=SC2016 # PHP code: each $ is PHP's
	coolify_php openbao-ok '
$settings = App\Models\InstanceSettings::findOrFail(0);
$settings->update(["webhook_allowed_internal_hosts" => collect($settings->webhook_allowed_internal_hosts ?? [])->push(getenv("BAO_HOST"))->unique()->values()->all()]);
$vault = new App\Services\VaultService(getenv("BAO_URL"), getenv("BAO_TOKEN"));
$keys = array_keys($vault->fetchSecrets("secret", "web"));
sort($keys);
echo $vault->validate() && $keys === ["API_KEY", "DB_PASSWORD"] ? "openbao-ok" : "openbao-refused", PHP_EOL;
' -e "BAO_HOST=$host" -e "BAO_URL=$url" -e "BAO_TOKEN=$token"
	echo "OpenBao runs at $url; Coolify allows it and reads secret/web" >&2

	echo "COOLIFY_TEST_SECRET_MANAGER_TYPE=vault"
	echo "COOLIFY_TEST_SECRET_MANAGER_TOKEN=$token"
	echo "COOLIFY_TEST_SECRET_MANAGER_BASE_URL=$url"
	echo 'COOLIFY_TEST_SECRET_MANAGER_SETTINGS={"mount":"secret","path":"web"}'
	echo "COOLIFY_TEST_SECRET_MANAGER_KEY=API_KEY"
	# The test process writes its own secrets through OpenBao's API; the runner reaches it here.
	echo "COOLIFY_TEST_SECRET_MANAGER_API_URL=http://127.0.0.1:8200"
}

for service in "$@"; do
	case "$service" in
	registry) start_registry ;;
	gitea) start_gitea ;;
	openbao) start_openbao ;;
	*) echo "unknown service: $service" >&2; exit 1 ;;
	esac
done
