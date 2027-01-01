#!/usr/bin/env bash
set -euo pipefail

: "${SOURCE:?missing source repository}" "${TARGET:?missing destination repository}" \
	"${VERSION:?missing destination tag}" "${DIGEST:?missing source digest}"

docker buildx imagetools create --tag "${TARGET}:${VERSION}" "${SOURCE}@${DIGEST}"
copied="$(docker buildx imagetools inspect "${TARGET}:${VERSION}" --format '{{json .Manifest}}' | jq -er .digest)"
if [ "$copied" != "$DIGEST" ]; then
	echo "::error::The copy has digest '${copied}', expected '${DIGEST}'"
	exit 1
fi

printf 'Verified %s:%s at %s\n' "$TARGET" "$VERSION" "$copied"
