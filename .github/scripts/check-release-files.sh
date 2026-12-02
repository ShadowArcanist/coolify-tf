#!/usr/bin/env bash
# Checks the files of a GoReleaser release in <dist> against what the Terraform Registry reads:
# a zip for each platform with the binary terraform-provider-coolify_v<version>, the manifest,
# the SHA256SUMS file with all of them, and its detached GPG signature. CI runs it after a
# snapshot release (signed with a throwaway key), so a broken release configuration fails before
# a tag.
#
#   .github/scripts/check-release-files.sh <dist>   (from the repository root)
set -euo pipefail

dist="${1:?dist directory of GoReleaser}"
name=terraform-provider-coolify
version="$(jq -r .version "$dist/metadata.json")"
sums="${name}_${version}_SHA256SUMS"
manifest="${name}_${version}_manifest.json"
failed=0
fail() {
	echo "::error::$*"
	failed=1
}

# The release uploads the manifest under its versioned name (release.extra_files); a snapshot
# does not copy it into dist.
[ -f "$dist/$manifest" ] || cp terraform-registry-manifest.json "$dist/$manifest"
cd "$dist"
zips=(./*.zip)
[ -e "${zips[0]}" ] || fail "no zip archives"
for zip in "${zips[@]}"; do
	zip="${zip#./}"
	platform="${zip#"${name}_${version}_"}"
	platform="${platform%.zip}"
	[[ "$platform" =~ ^[a-z0-9]+_[a-z0-9]+$ ]] || fail "$zip: the name is not ${name}_${version}_<os>_<arch>.zip"
	binary="${name}_v${version}"
	[[ "$platform" == windows_* ]] && binary="$binary.exe"
	# Next to README.md, LICENSE and CHANGELOG.md (GoReleaser's default files), at the top level.
	unzip -Z1 "$zip" | grep -qxF "$binary" || fail "$zip: no $binary at the top level"
	grep -q "  $zip\$" "$sums" || fail "$sums: no line for $zip"
done
for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64 windows_amd64; do
	[ -f "${name}_${version}_${platform}.zip" ] || fail "no zip for $platform"
done

[ "$(jq -c .metadata.protocol_versions "$manifest")" = '["6.0"]' ] || fail "$manifest: protocol_versions is not [\"6.0\"]"
grep -q "  $manifest\$" "$sums" || fail "$sums: no line for $manifest"
sha256sum --check --strict "$sums" || fail "$sums: a checksum does not match"
gpg --verify "$sums.sig" "$sums" || fail "$sums.sig: not a valid signature of $sums"

[ "$failed" = 0 ] && echo "${#zips[@]} archives, the manifest, $sums and its signature are good"
exit "$failed"
