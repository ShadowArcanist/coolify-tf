#!/usr/bin/env bash
# The fake cloud and Cloudflare APIs (internal/fakeapis) for the throwaway Coolify of coolify-up.sh,
# which calls "start" and "configure". No real account, nothing is bought, no secret: the tokens are
# fixed and work only at the fakes. For CI runners only: it uses sudo and docker.
#
#   .github/scripts/fake-apis.sh start <commit> <pool size> <compose override>
#       Before "docker compose up" (the coolify network must exist). Builds the fake, makes a CA
#       and a certificate for the five API host names, and starts the fake on the coolify network.
#       Writes the compose override for the coolify service: the host names at the fake's address
#       (extra_hosts) and the runner's CA bundle plus the fake CA, read-only over the container's
#       /etc/ssl/certs/ca-certificates.crt (PHP's curl reads only that file). Only this Coolify
#       trusts the CA, and the CA key is never written to disk.
#       With a pool size above 0 it also starts that many pool servers: Coolify's own test server
#       (docker/testing-host/Dockerfile at the commit: Debian with sshd and the Docker CLI on this
#       runner's Docker) on the coolify network, with an empty /root/.ssh that the fake shares. A
#       machine that Coolify buys becomes a free pool server: the fake writes the SSH keys that
#       Coolify sent into its authorized_keys, so Coolify can validate it over SSH.
#   .github/scripts/fake-apis.sh configure <version> [full]
#       After Coolify is up and the API token exists. Proves that Coolify's PHP reaches every fake
#       over TLS, sets public addresses of the localhost server for the DNS tests (from v4.6), and
#       prints the test variables (key=value lines for $GITHUB_ENV).
#   .github/scripts/fake-apis.sh check
#       After the tests: prints what is left at the fakes and fails when a Hetzner, DigitalOcean
#       or Vultr machine was not deleted (Coolify deletes them in a background job, so it waits).
#       Hostinger machines stay: Coolify cannot cancel a Hostinger VPS.
set -euo pipefail

dir=/data/coolify-ci/fakeapis
pool_dir=/data/coolify-ci/pool
hosts=(api.hetzner.cloud api.digitalocean.com api.vultr.com developers.hostinger.com api.cloudflare.com)
cloud_token=fake-cloud-token
cloudflare_token=fake-cloudflare-token
zone=example.com

fake_ip() {
	sudo docker inspect -f '{{(index .NetworkSettings.Networks "coolify").IPAddress}}' "$1"
}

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

start() {
	local commit="${1:?commit}" pool_size="${2:?pool size}" override="${3:?compose override file}"
	local repo raw ip pool="" i name
	[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || { echo "not a full commit: $commit" >&2; return 1; }
	[[ "$pool_size" =~ ^[0-9]+$ ]] || { echo "not a pool size: $pool_size" >&2; return 1; }
	repo="$(cd "$(dirname "$0")/../.." && pwd)"
	raw="https://raw.githubusercontent.com/coollabsio/coolify/$commit"

	sudo mkdir -p "$dir/bin" "$dir/certs" "$pool_dir"
	sudo chown -R "$(id -u):$(id -g)" "$dir"
	CGO_ENABLED=0 go -C "$repo" build -o "$dir/bin/fakeapis" ./internal/fakeapis/cmd/fakeapis
	"$dir/bin/fakeapis" -write-certs "$dir/certs"
	{ cat /etc/ssl/certs/ca-certificates.crt; echo; cat "$dir/certs/ca.pem"; } >"$dir/bundle.pem"
	chmod 644 "$dir/bundle.pem"
	# An image with only the static binary: nothing to pull.
	printf 'FROM scratch\nCOPY fakeapis /fakeapis\nENTRYPOINT ["/fakeapis"]\n' |
		sudo DOCKER_BUILDKIT=1 docker build -q -t coolify-ci-fakeapis:local -f - "$dir/bin" >/dev/null

	if [ "$pool_size" -gt 0 ]; then
		mkdir -p "$dir/testing-host"
		curl -fsSL --retry 3 "$raw/docker/testing-host/Dockerfile" -o "$dir/testing-host/Dockerfile"
		echo "Building Coolify's test server image" >&2
		sudo DOCKER_BUILDKIT=1 docker build -q -t coolify-ci-testing-host:local "$dir/testing-host" >/dev/null
		for i in $(seq 1 "$pool_size"); do
			name="coolify-ci-pool-$i"
			# Root's .ssh, empty: the image's development key is not kept. sshd wants it owned by
			# root and closed to others.
			sudo install -d -m 700 -o root -g root "$pool_dir/$i"
			sudo docker run -d --name "$name" --init --restart unless-stopped --network coolify \
				-v /var/run/docker.sock:/var/run/docker.sock -v "$pool_dir/$i:/root/.ssh" coolify-ci-testing-host:local >/dev/null
			if sudo docker exec "$name" sh -c 'test -s /root/.ssh/authorized_keys'; then
				echo "$name has keys in /root/.ssh/authorized_keys before any machine was bought" >&2
				return 1
			fi
			pool+="${pool:+,}$(fake_ip "$name")=/pool/$i"
		done
		echo "Pool servers: $pool" >&2
	fi

	sudo docker run -d --name coolify-ci-fakeapis --restart unless-stopped --network coolify \
		-v "$dir/certs:/certs:ro" -v "$pool_dir:/pool" coolify-ci-fakeapis:local \
		-cert /certs/cert.pem -key /certs/key.pem -cloud-token "$cloud_token" -cloudflare-token "$cloudflare_token" \
		-zone "$zone" -pool "$pool" >/dev/null
	ip="$(fake_ip coolify-ci-fakeapis)"
	wait_for "the fake APIs" curl -fsS "http://$ip:8080/state"
	# TLS with the fake CA and the token, as Coolify will call it.
	curl -fsS --cacert "$dir/certs/ca.pem" --resolve "api.hetzner.cloud:443:$ip" \
		-H "Authorization: Bearer $cloud_token" https://api.hetzner.cloud/v1/servers >/dev/null

	{
		echo "# The fake cloud and Cloudflare APIs (.github/scripts/fake-apis.sh)."
		echo "services:"
		echo "  coolify:"
		echo "    extra_hosts:"
		for host in "${hosts[@]}"; do echo "      - \"$host:$ip\""; done
		echo "    volumes:"
		echo "      - \"$dir/bundle.pem:/etc/ssl/certs/ca-certificates.crt:ro\""
	} | sudo tee "$override" >/dev/null
	echo "The fake APIs run at $ip" >&2
}

configure() {
	local version="${1:?version}" mode="${2:-}" output addresses=""
	# Laravel's Http client (Guzzle, PHP's curl), as the cloud and Cloudflare services call it.
	# shellcheck disable=SC2016 # PHP code: each $ is PHP's, not the shell's
	output="$(sudo docker exec -e "CLOUD_TOKEN=$cloud_token" -e "CLOUDFLARE_TOKEN=$cloudflare_token" coolify php artisan tinker --execute '
$calls = [
    ["https://api.hetzner.cloud/v1/servers", getenv("CLOUD_TOKEN")],
    ["https://api.digitalocean.com/v2/account", getenv("CLOUD_TOKEN")],
    ["https://api.vultr.com/v2/account", getenv("CLOUD_TOKEN")],
    ["https://developers.hostinger.com/api/vps/v1/virtual-machines", getenv("CLOUD_TOKEN")],
    ["https://api.cloudflare.com/client/v4/user/tokens/verify", getenv("CLOUDFLARE_TOKEN")],
];
$ok = true;
foreach ($calls as [$url, $token]) {
    try {
        $status = Illuminate\Support\Facades\Http::withToken($token)->acceptJson()->timeout(10)->get($url)->status();
    } catch (Throwable $e) {
        $status = $e->getMessage();
    }
    echo $url, " ", $status, PHP_EOL;
    $ok = $ok && $status === 200;
}
echo $ok ? "fakes-ok" : "fakes-unreachable", PHP_EOL;
' 2>&1 || true)"
	if ! grep -qx fakes-ok <<<"$output"; then
		printf 'Coolify does not reach the fake APIs. tinker output:\n%s\n' "$output" >&2
		return 1
	fi
	echo "Coolify reaches every fake API over TLS" >&2

	# The DNS records point to the public addresses of the localhost server: the instance settings
	# public_ipv4 and public_ipv6 (Coolify fills them at start from ifconfig.io; v4.7 only when
	# empty). Documentation addresses, if Coolify takes them as public (DnsRecordHints, PHP's
	# FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE); nothing leaves the runner.
	case "$version" in
	v4.5.*) ;;
	*)
		# shellcheck disable=SC2016 # PHP code
		output="$(sudo docker exec coolify php artisan tinker --execute '
$pick = fn (array $candidates) => collect($candidates)->first(fn ($a) => App\Support\DnsRecordHints::isPublicAddress($a));
$v4 = $pick(["203.0.113.10", "198.51.100.10", "192.0.2.10"]);
$v6 = $pick(["2001:db8::10", "2606:4700:4700::10"]);
App\Models\InstanceSettings::findOrFail(0)->update(["public_ipv4" => $v4, "public_ipv6" => $v6]);
$s = App\Models\InstanceSettings::findOrFail(0)->fresh();
echo "dns-addresses=", $s->public_ipv4, ",", $s->public_ipv6, PHP_EOL;
' 2>&1 || true)"
		addresses="$(sed -n 's/^dns-addresses=//p' <<<"$output" | tail -n1)"
		if [[ ! "$addresses" =~ ^[0-9.]+,[0-9a-f:]+$ ]]; then
			printf 'Could not set the public addresses of the localhost server. tinker output:\n%s\n' "$output" >&2
			return 1
		fi
		echo "Public addresses of the localhost server: $addresses" >&2
		;;
	esac

	echo "COOLIFY_TEST_FAKE_CLOUDS=1"
	# The admin endpoint of the fake (GET /state), for the tests that check what Coolify sent.
	echo "COOLIFY_TEST_FAKE_APIS_URL=http://$(fake_ip coolify-ci-fakeapis):8080"
	echo "COOLIFY_TEST_CLOUD_PROVIDER=hetzner"
	echo "COOLIFY_TEST_CLOUD_TOKEN=$cloud_token"
	if [ "$mode" = full ]; then echo "COOLIFY_TEST_CLOUD_SERVERS=1"; fi
	echo "COOLIFY_TEST_CLOUDFLARE_TOKEN=$cloudflare_token"
	echo "COOLIFY_TEST_CLOUDFLARE_ZONE=$zone"
	if [ -n "$addresses" ]; then echo "COOLIFY_TEST_DNS_ADDRESSES=$addresses"; fi
}

check() {
	local ip state left
	ip="$(fake_ip coolify-ci-fakeapis)"
	for _ in $(seq 1 60); do
		state="$(curl -fsS "http://$ip:8080/state")"
		left="$(jq '.machines.hetzner + .machines.digitalocean + .machines.vultr' <<<"$state")"
		[ "$left" -eq 0 ] && break
		sleep 3
	done
	jq -r '"Left at the fakes: \(.machines | to_entries | map("\(.value) \(.key)") | join(", ")) machines, \(.records) Cloudflare records; pool servers \(.pool_free) of \(.pool_size) free",
		(.details[] | "  " + .)' <<<"$state"
	if [ "$(jq .unplaced <<<"$state")" -gt 0 ]; then
		echo "::warning title=Fake clouds::$(jq .unplaced <<<"$state") machines got no pool server: Coolify could not validate them. Raise the pool size in coolify-up.sh."
	fi
	if [ "$left" -ne 0 ]; then
		echo "::error title=Fake clouds::$left Hetzner, DigitalOcean or Vultr machines were not deleted after the tests"
		return 1
	fi
}

command="${1:?command: start, configure or check}"
shift
case "$command" in
start) start "$@" ;;
configure) configure "$@" ;;
check) check ;;
*) echo "unknown command: $command" >&2; exit 1 ;;
esac
