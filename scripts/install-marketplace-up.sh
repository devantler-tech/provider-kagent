#!/usr/bin/env bash
# cspell:words alnum redir
set -euo pipefail

# The Linux amd64 bundle and checksum are from Upbound's formula.
# https://github.com/upbound/homebrew-tap/blob/d1b90cad8b08dda242a9ea3b2e32da9f041019fa/Formula/up.rb
bundle_url=https://cli.upbound.io/stable/v0.56.0/bundle/linux_amd64/up.tar.gz
bundle_sha256=933962be3af2793dd1145bfe5101dd75e25271136ac916544d1af39993d160af
tool_dir="${RUNNER_TEMP:?The runner temporary directory is required}/marketplace-up"
mkdir -p "$tool_dir"
bundle="${tool_dir}/up.tar.gz"
curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
	--retry 2 --max-time 60 --output "$bundle" "$bundle_url"
printf '%s  %s\n' "$bundle_sha256" "$bundle" | sha256sum --check
member=$(tar -tzf "$bundle" | grep -Ex '(\./)?([[:alnum:]_.-]+/)?up')
tar -xOzf "$bundle" -- "$member" >"${tool_dir}/up"
chmod 0755 "${tool_dir}/up"
