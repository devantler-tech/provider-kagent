#!/usr/bin/env bash
set -euo pipefail

selector="$(dirname -- "${BASH_SOURCE[0]}")/select-provider-release-digest.sh"
base=sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
asset=sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
unexpected=sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc
uppercase=sha256:Aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa

fail() {
	printf 'FAIL %s\n' "$1" >&2
	exit 1
}

expect_success() {
	local name="$1" digest="$2" marketplace_assets="$3" output expected
	shift 3
	output="$(bash "$selector" "$@")" || fail "$name returned an error"
	printf -v expected 'digest=%s\nmarketplace_assets=%s' "$digest" "$marketplace_assets"
	[[ "$output" == "$expected" ]] || fail "$name returned incorrect outputs"
}

expect_failure() {
	local name="$1" output
	shift
	if output="$(bash "$selector" "$@" 2>/dev/null)"; then
		fail "$name succeeded"
	fi
	[[ -z "$output" ]] || fail "$name wrote to stdout"
}

expect_success 'base without asset' "$base" false "$base" "$base"
expect_success 'base with verified asset' "$base" false "$base" "$base" "$asset"
expect_success 'verified asset' "$asset" true "$base" "$asset" "$asset"

expect_failure 'missing base and observed digests'
expect_failure 'missing observed digest' "$base"
expect_failure 'extra argument' "$base" "$asset" "$asset" "$unexpected"
expect_failure 'empty base digest' '' "$base"
expect_failure 'uppercase base digest' "$uppercase" "$base"
expect_failure 'empty observed digest' "$base" ''
expect_failure 'short observed digest' "$base" 'sha256:abc'
expect_failure 'multiline observed digest' "$base" "$base"$'\n'
expect_failure 'empty verified asset digest' "$base" "$base" ''
expect_failure 'malformed verified asset digest' "$base" "$base" 'sha512:abcd'
expect_failure 'verified asset digest equals base digest' "$base" "$base" "$base"
expect_failure 'unexpected observed digest without asset' "$base" "$unexpected"
expect_failure 'unexpected observed digest with verified asset' "$base" "$unexpected" "$asset"

printf '%s\n' 'Provider release digest selection tests passed.'
