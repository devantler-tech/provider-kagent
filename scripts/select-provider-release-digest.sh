#!/usr/bin/env bash
set -euo pipefail

fail() {
	printf 'select-provider-release-digest: %s\n' "$1" >&2
	exit 1
}

(( $# >= 2 && $# <= 3 )) || fail 'expected the base digest, observed digest and optional verified asset digest'

digest_pattern='^sha256:[0123456789abcdef]{64}$'
base_digest="$1"
observed_digest="$2"
verified_asset_digest="${3-}"

[[ "$base_digest" =~ $digest_pattern ]] || fail 'invalid base digest'
[[ "$observed_digest" =~ $digest_pattern ]] || fail 'invalid observed digest'
if (( $# == 3 )); then
	[[ "$verified_asset_digest" =~ $digest_pattern ]] || fail 'invalid verified asset digest'
	[[ "$verified_asset_digest" != "$base_digest" ]] || fail 'verified asset digest must differ from the base digest'
fi

if [[ "$observed_digest" == "$base_digest" ]]; then
	marketplace_assets=false
elif [[ "$observed_digest" == "$verified_asset_digest" ]]; then
	marketplace_assets=true
else
	fail 'observed digest differs from the base and verified asset digests'
fi

printf 'digest=%s\nmarketplace_assets=%s\n' "$observed_digest" "$marketplace_assets"
