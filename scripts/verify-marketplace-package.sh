#!/usr/bin/env bash
# cspell:words argjson nodev nosuid tmpfs
set -euo pipefail

fail() {
	printf '::error::%s\n' "$1" >&2
	exit 1
}

require_digest() {
	[[ "$1" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "Invalid SHA-256 digest for $2"
}

usage() {
	fail 'Usage: verify-marketplace-package.sh /absolute/path/to/verified/up [--verify-install | --publish-verified-assets TAG SHA256]'
}

[[ $# -ge 1 && "$1" == /* && -f "$1" && -x "$1" ]] || usage
up="$1"
mode="${2:-}"
script_dir="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
extensions="${script_dir%/*}/extensions"
icon="${extensions}/icons/icon.svg"
[[ -s "$icon" ]] || fail 'The Marketplace icon is missing or empty'

# Keep the public inputs in sync with the package copy fixture in ci.yml.
source=ghcr.io/devantler-tech/provider-kagent
version=v1.0.1
source_digest=sha256:fb02e587f8e17437d5ed40ede043eca3236feecc279f89d7c2352ba85794b2a0
registry_image=docker.io/library/registry:3@sha256:b16f50434f3fc0f545c4b340b166b0d80f229c027859729bff1407396d006586
case "$mode" in
'') [[ $# -eq 1 ]] || usage ;;
--verify-install) [[ $# -eq 2 ]] || usage ;;
--publish-verified-assets)
	[[ $# -eq 4 ]] || usage
	version="$3"
	source_digest="$4"
	[[ "${GITHUB_REPOSITORY:-}" == devantler-tech/provider-kagent && "${GITHUB_REF:-}" == "refs/tags/${version}" ]] ||
		fail 'Publishing assets requires the matching provider release tag'
	bash "${script_dir}/release-version.sh" "${GITHUB_REF_TYPE:-}" "$version" >/dev/null
	;;
*) usage ;;
esac
require_digest "$source_digest" 'the published package'
require_digest "${registry_image##*@}" 'the registry image'

registry="$(docker run --detach --publish 127.0.0.1::5000 "$registry_image")"
archive_file=''
kubeconfig=''
cluster_name="marketplace-${registry:0:12}"
cleanup() {
	local status=$?
	if [[ -n "$kubeconfig" ]]; then
		KUBECONFIG="$kubeconfig" make -C "${script_dir%/*}" controlplane.down KIND_CLUSTER_NAME="$cluster_name" || status=1
		rm -- "$kubeconfig" || status=1
	fi
	if [[ -n "$archive_file" ]]; then
		rm -- "$archive_file" || status=1
	fi
	docker stop "$registry" >/dev/null || status=1
	docker rm --volumes "$registry" >/dev/null || status=1
	exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

address="$(docker port "$registry" 5000/tcp)"
[[ "$address" =~ ^127\.0\.0\.1:[0-9]+$ ]] || fail 'The registry port must be bound to loopback'
registry_api="http://${address}/v2"
seed_repo=provider-kagent-source
trial_repo=provider-kagent-trial
copy_repo=provider-kagent-copy

registry_curl() {
	curl --disable --fail --silent --show-error --proxy '' --max-time 60 "$@"
}

manifest_types='Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.oci.artifact.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json'
manifest_digest() {
	registry_curl --head --output /dev/null --write-out '%header{docker-content-digest}' \
		--header "$manifest_types" "${registry_api}/$1/manifests/$2"
}

registry_curl --retry 20 --retry-all-errors --retry-delay 1 --max-time 2 "${registry_api}/" >/dev/null
SOURCE="$source" TARGET="${address}/${seed_repo}" VERSION="$version" DIGEST="$source_digest" \
	"${script_dir}/copy-provider-package.sh"

source_index="$(registry_curl --header "$manifest_types" "${registry_api}/${seed_repo}/manifests/${source_digest}")"
runtime_digests="$(jq -er '
	[.manifests[] | select(.platform.os == "linux")] | sort_by(.platform.architecture)
	| if map(.platform.architecture) == ["amd64", "arm64"] then .[].digest
	  else error("Expected linux/amd64 and linux/arm64 descriptors in the source package")
	  end
' <<<"$source_index")"

# Share the registry's loopback interface and give Up temporary config and archive space.
docker run --rm --network "container:${registry}" --read-only --cap-drop ALL \
	--security-opt no-new-privileges \
	--tmpfs /tmp:rw,nosuid,nodev,noexec,size=16m \
	--tmpfs /root/.up:rw,nosuid,nodev,noexec,size=16m \
	--mount "type=bind,source=${up},target=/up,readonly" \
	--mount "type=bind,source=${extensions},target=/extensions,readonly" \
	--entrypoint /bin/sh "$registry_image" -ec '/up config set telemetry.disabled true; exec /up xpkg append "$@"' -- \
	--extensions-root /extensions --destination "127.0.0.1:5000/${trial_repo}:${version}" \
	"127.0.0.1:5000/${seed_repo}@${source_digest}"

trial_digest="$(manifest_digest "$trial_repo" "$version")"
require_digest "$trial_digest" 'the trial index'
trial_api="${registry_api}/${trial_repo}"
trial_index="$(registry_curl --header "$manifest_types" "${trial_api}/manifests/${trial_digest}")"
artifact_digest="$(jq -er --argjson source "$source_index" '
	if .schemaVersion != 2 or .mediaType != "application/vnd.oci.image.index.v1+json" then
		error("Expected the trial package to be an OCI image index")
	elif (.manifests | length) != ($source.manifests | length + 1)
		or ($source.manifests - .manifests | length) != 0 then
		error("The trial index must preserve the source descriptors and add one descriptor")
	else
		(.manifests - $source.manifests)
		| if length == 1 then .[0].digest else error("The trial index has no new descriptor") end
	end
' <<<"$trial_index")"
require_digest "$artifact_digest" 'the extension artifact'

while IFS= read -r runtime_digest; do
	require_digest "$runtime_digest" 'a Linux runtime manifest'
	[[ "$(manifest_digest "$trial_repo" "$runtime_digest")" == "$runtime_digest" ]] ||
		fail "The trial repository is missing runtime manifest ${runtime_digest}"
done <<<"$runtime_digests"

artifact="$(registry_curl --header "$manifest_types" "${trial_api}/manifests/${artifact_digest}")"
archive_digest="$(jq -er '
	(.layers // .blobs)
	| if type == "array" and length == 1 then .[0].digest
	  else error("Expected one archive in the extension artifact")
	  end
' <<<"$artifact")"
require_digest "$archive_digest" 'the extension archive'
archive_url="${trial_api}/blobs/${archive_digest}"

archive_file="$(mktemp)"
registry_curl "$archive_url" >"$archive_file"
if ! member="$(tar -tf "$archive_file" | grep -Ex '(\./)?icons/icon\.svg')"; then
	fail 'The extension archive does not contain icons/icon.svg'
fi
if [[ "$member" != icons/icon.svg && "$member" != ./icons/icon.svg ]]; then
	fail 'The extension archive contains more than one icons/icon.svg entry'
fi
if ! tar -xOf "$archive_file" -- "$member" | cmp -s "$icon" -; then
	fail 'The archived Marketplace icon differs from extensions/icons/icon.svg'
fi

SOURCE="${address}/${trial_repo}" TARGET="${address}/${copy_repo}" VERSION="$version" DIGEST="$trial_digest" \
	"${script_dir}/copy-provider-package.sh"
printf 'Verified %s preserves linux/amd64 and linux/arm64, contains the exact icon, and copies by digest.\n' "$trial_digest"

if [[ "$mode" == --verify-install ]]; then
	[[ "$registry" =~ ^[0-9a-f]{64}$ ]] || fail 'The test registry must have a Docker container ID'
	kubeconfig="$(mktemp)"
	KUBECONFIG="$kubeconfig" make -C "${script_dir%/*}" controlplane.up KIND_CLUSTER_NAME="$cluster_name"
	KUBECONFIG="$kubeconfig" MARKETPLACE_TEST_REGISTRY="$registry" MARKETPLACE_TEST_DIGEST="$trial_digest" \
		make -C "${script_dir%/*}" verify-marketplace-install KIND_CLUSTER_NAME="$cluster_name"
fi

if [[ "$mode" == --publish-verified-assets ]]; then
	# Record the verified candidate before changing the tag. A later registry
	# read can still identify it if the copy reports an error after uploading it.
	printf '%s\n' "$trial_digest" >"${RUNNER_TEMP:?The runner temporary directory is required}/marketplace-candidate-digest"
	SOURCE="${address}/${copy_repo}" TARGET="$source" VERSION="$version" DIGEST="$trial_digest" \
		"${script_dir}/copy-provider-package.sh"
fi
