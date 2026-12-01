#!/usr/bin/env bash
# Prints the packages of one acceptance test group, for go test. Each group runs in its own job
# with its own Coolify, so the groups run at the same time and one failure does not hide the
# others. A package in no group goes into "rest", so a new package is never left out.
#
#   .github/scripts/acceptance-packages.sh <group>
#
# Groups: databases, apps, env, services, rest; "full" (the job whose token has every
# permission) runs every package, and there only the tests that call acctest.Privileged
# (COOLIFY_TEST_PRIVILEGED=only; the other groups skip them with "skip"), so each test runs once.
set -euo pipefail

group="${1:?group: databases, apps, env, services, rest or full}"

packages() {
	case "$1" in
	databases) echo "database databasebackup s3storage" ;;
	apps) echo "application actions gitapp dns secretmanager integration" ;;
	env) echo "env storage" ;;
	services) echo "service scheduledtask project privatekey tag team" ;;
	*) echo "unknown group: $1" >&2; return 1 ;;
	esac
}

all="$(go list ./internal/... | sed 's|.*/internal/||')"
if [ "$group" = full ]; then
	for pkg in $all; do echo "./internal/$pkg/"; done
elif [ "$group" = rest ]; then
	named=" $(packages databases) $(packages apps) $(packages env) $(packages services) "
	for pkg in $all; do
		case "$named" in *" $pkg "*) ;; *) echo "./internal/$pkg/" ;; esac
	done
else
	list="$(packages "$group")"
	for pkg in $list; do
		grep -qx "$pkg" <<<"$all" || { echo "no package internal/$pkg" >&2; exit 1; }
		echo "./internal/$pkg/"
	done
fi
