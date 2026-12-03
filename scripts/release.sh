#!/usr/bin/env bash
# Releases the provider, as docs-src/internal/releasing.md says. On main it writes the change
# files (.changes/) into a dated section of CHANGELOG.md, removes them, and makes a signed commit
# and a signed tag. On a version branch (v4.8.x, v5.x) it makes only a pre-release: a signed tag
# on the newest commit; the change files stay for the release of main after the merge. Then it
# asks to push; the tag starts the Release workflow. Nothing leaves this machine before you say
# yes. The version comes from the tag only (GoReleaser sets it in the binary), so no other file
# changes.
#
#   scripts/release.sh VERSION   # 0.1.0, 0.1.0-beta.1, 1.0.0-rc.1
set -euo pipefail

die() {
	echo "$*" >&2
	exit 1
}

version="${1:?VERSION, such as 0.1.0-beta.1}"
version="${version#v}"
tag="v$version"
cd "$(git rev-parse --show-toplevel)"

[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$ ]] ||
	die "$version is not a release version: 0.1.0, 0.1.0-alpha.1, 0.1.0-beta.1, or 0.1.0-rc.1"
branch="$(git branch --show-current)"
if [ "$branch" != main ]; then
	[[ "$branch" =~ ^v[0-9]+(\.[0-9]+)?\.x$ ]] || die "Release from main or a version branch (v4.8.x, v5.x)."
	[[ "$version" == *-* ]] ||
		die "A version branch makes only pre-releases: $version-beta.1, not $version."
fi
[ -z "$(git status --porcelain --untracked-files=no)" ] || die "Commit or stash your changes first."
git fetch --quiet --tags origin "$branch"
[ "$(git rev-parse HEAD)" = "$(git rev-parse "origin/$branch")" ] || die "$branch is not the same as origin/$branch."
! git rev-parse --quiet --verify "refs/tags/$tag" >/dev/null || die "$tag exists already."

# The newest release before this one: the first version heading of CHANGELOG.md.
current="$(sed -n 's/^## \([^ ]*\) (.*/\1/p' CHANGELOG.md | head -n 1)"
if [ -n "$current" ]; then
	python3 -I - "$version" "$current" <<'PY' || die "$version is not newer than $current."
import sys

def key(version):
    core, _, pre = version.partition("-")
    parts = [(0, int(p), "") if p.isdigit() else (1, 0, p) for p in pre.split(".")] if pre else []
    # A release sorts after its pre-releases.
    return tuple(map(int, core.split("."))), (not pre, parts)

sys.exit(0 if key(sys.argv[1]) > key(sys.argv[2]) else 1)
PY
fi
notes="$(scripts/change.sh --notes)"
[ -n "$notes" ] || die "No change files in .changes/: add them with scripts/change.sh."

if [ "$branch" != main ]; then
	git tag -s "$tag" -m "$tag"
	printf '%s on %s (%s):\n\n%s\n\n' "$tag" "$branch" "$(git log -1 --format='%h %s')" "$notes"
	read -r -p "Push $tag to origin? The tag starts the Release workflow. [y/N] " answer
	if [ "$answer" = y ]; then
		git push origin "$tag"
	else
		echo "Not pushed. To undo: git tag -d $tag"
	fi
	exit 0
fi

{
	printf '## %s (%s)\n\n%s\n' "$version" "$(date -u +%Y-%m-%d)" "$notes"
	if [ -s CHANGELOG.md ]; then
		printf '\n'
		cat CHANGELOG.md
	fi
} >CHANGELOG.md.new
mv CHANGELOG.md.new CHANGELOG.md
git rm --quiet .changes/*.md
git add CHANGELOG.md
git commit --quiet -S -m "chore(release): set the version to $version"
git tag -s "$tag" -m "$tag"
git show --stat --format='%h %s' HEAD | head -n 5
echo
read -r -p "Push main and $tag to origin? The tag starts the Release workflow. [y/N] " answer
if [ "$answer" = y ]; then
	git push --atomic origin main "$tag"
else
	echo "Not pushed. To undo: git tag -d $tag && git reset --hard HEAD~1"
fi
