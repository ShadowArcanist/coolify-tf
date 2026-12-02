#!/usr/bin/env bash
# Runs the acceptance tests of one group, one package after the other (they share the group's
# Coolify), each in its own collapsible log group, and writes a summary for the run page: pass,
# fail and skip counts per package, and each failed test with its first error lines and its
# COOLIFY_TEST_SEED. Every package runs even when an earlier one fails; the script fails at the
# end when any package failed.
#
#   .github/scripts/run-acceptance.sh <group> [go test flags...]
set -euo pipefail

group="${1:?group, see acceptance-packages.sh}"
shift
summary="${GITHUB_STEP_SUMMARY:-/dev/null}"
log_dir="$(mktemp -d)"
trap 'rm -rf "$log_dir"' EXIT

mapfile -t packages < <("$(dirname "$0")/acceptance-packages.sh" "$group")

# The tests of the group. The cloud server groups split cloudserver by cloud; the last one runs
# what the others do not, so a new cloud is never left out.
case "$group" in
full-cloud-hetzner) tests=(-run '^TestAcc(Hetzner|Hostinger)') ;;
full-cloud-digitalocean) tests=(-run '^TestAccDigitalOcean') ;;
full-cloud-vultr) tests=(-run '^TestAcc' -skip '^TestAcc(Hetzner|Hostinger|DigitalOcean)') ;;
full-cloud-*) echo "unknown group: $group" >&2; exit 1 ;;
*) tests=(-run '^TestAcc') ;;
esac

{
	echo "### Acceptance tests: group $group"
	echo
	echo "| Package | Pass | Fail | Skip |"
	echo "|---|---|---|---|"
} >>"$summary"

failed=0
failures=""
for pkg in "${packages[@]}"; do
	name="${pkg#./internal/}"
	name="${name%/}"
	log="$log_dir/${name//\//_}.log" # fakeapis/cmd/fakeapis: no directories
	echo "::group::$name"
	status=0
	go test -v -cover "${tests[@]}" "$@" "$pkg" 2>&1 | tee "$log" || status=$?
	echo "::endgroup::"
	pass="$(grep -c -- '^--- PASS' "$log" || true)"
	fail="$(grep -c -- '^--- FAIL' "$log" || true)"
	skip="$(grep -c -- '^--- SKIP' "$log" || true)"
	echo "| $name | $pass | $fail | $skip |" >>"$summary"
	if [ "$status" -ne 0 ]; then
		failed=1
		echo "::error title=Acceptance tests failed::$name: $fail failed test(s), see the summary"
		# Each failed test: its name and the first lines of its output (the error and the seed).
		while read -r test; do
			failures+=$'\n'"#### $name: $test"$'\n\n```\n'
			failures+="$(awk -v t="$test" '
				$0 ~ "^=== RUN   " t "$" { on = 1; next }
				on && /^(=== RUN|--- (PASS|FAIL|SKIP))/ { exit }
				on { print; if (++n == 25) exit }
			' "$log")"
			failures+=$'\n```\n'
		done < <(sed -n 's/^--- FAIL: \([^ ]*\).*/\1/p' "$log")
		if [ "$fail" -eq 0 ]; then
			failures+=$'\n'"#### $name: the package failed outside a test"$'\n\n```\n'"$(tail -n 25 "$log")"$'\n```\n'
		fi
	fi
done

if [ -n "$failures" ]; then
	{
		echo
		echo "### Failures"
		echo "$failures"
	} >>"$summary"
fi
exit "$failed"
