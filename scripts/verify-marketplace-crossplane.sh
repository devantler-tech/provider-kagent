#!/usr/bin/env bash
# cspell:words deploymentruntimeconfigs trunc
set -euo pipefail

fail() {
	printf '::error::%s\n' "$1" >&2
	exit 1
}

[[ $# == 4 ]] || fail 'Usage: verify-marketplace-crossplane.sh KUBECTL CLUSTER REGISTRY_CONTAINER DIGEST'
kubectl="$1"
cluster="$2"
registry="$3"
digest="$4"
kubeconfig="${KUBECONFIG:-}"

command -v -- "$kubectl" >/dev/null 2>&1 || fail 'kubectl is required'
[[ "$cluster" =~ ^marketplace-[0-9a-f]{12}$ ]] || fail 'Expected a disposable Marketplace Kind cluster name'
[[ "$registry" =~ ^[0-9a-f]{64}$ ]] || fail 'Expected a full Docker registry container ID'
[[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || fail 'Expected a SHA-256 package digest'
[[ "$kubeconfig" == /* && "$kubeconfig" != *:* && -f "$kubeconfig" && -r "$kubeconfig" ]] ||
	fail 'KUBECONFIG must name one readable file for the disposable cluster'

script_dir="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
runtime_config="${script_dir}/../cluster/local/runtimeconfig.yaml"
[[ -r "$runtime_config" ]] || fail 'The local provider runtime config is missing'

docker_local() {
	timeout --kill-after=5s 30s docker "$@" 2>/dev/null
}

kube() {
	"$kubectl" --kubeconfig "$kubeconfig" --context "kind-${cluster}" "$@"
}

# Match the context to this Docker node before making any changes.
node="$(docker_local ps --no-trunc --format '{{.ID}}' \
	--filter "name=^/${cluster}-control-plane$" \
	--filter "label=io.x-k8s.kind.cluster=${cluster}" \
	--filter 'label=io.x-k8s.kind.role=control-plane' --filter network=kind)" ||
	fail 'Could not identify the Kind control-plane container'
[[ "$node" =~ ^[0-9a-f]{64}$ ]] || fail 'Expected one Kind control-plane container on the kind network'
api_address="$(docker_local port "$node" 6443/tcp)" || fail 'Could not find the Kind API port'
[[ "$api_address" =~ ^127\.0\.0\.1:[0-9]+$ ]] || fail 'The Kind API port must be bound to loopback'
context_endpoint="$(kube config view --minify \
	-o 'jsonpath={.contexts[0].name}{" "}{.clusters[0].cluster.server}{" "}{.clusters[0].cluster.proxy-url}' 2>/dev/null)" ||
	fail 'Could not read the disposable Kind context'
[[ "$context_endpoint" == "kind-${cluster} https://${api_address} " ]] ||
	fail 'The kubeconfig context must point directly to the disposable Kind API port'

registry_port="$(docker_local port "$registry" 5000/tcp)" || fail 'Could not find the test registry port'
[[ "$registry_port" =~ ^127\.0\.0\.1:[0-9]+$ ]] || fail 'The test registry port must be bound to loopback'

registry_bridge_ip() {
	docker_local container inspect --format '{{with index .NetworkSettings.Networks "kind"}}{{.IPAddress}}{{end}}' "$registry"
}

registry_ip="$(registry_bridge_ip)" || fail 'Could not inspect the test registry network'
if [[ -z "$registry_ip" ]]; then
	docker_local network connect kind "$registry" >/dev/null || fail 'Could not attach the test registry to the kind network'
	registry_ip="$(registry_bridge_ip)" || fail 'Could not inspect the test registry network'
fi

# The package resolver uses HTTP for private IPv4 addresses. Containerd needs
# the matching endpoint to pull the runtime image from the same package.
octet='(25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])'
[[ "$registry_ip" =~ ^(10\.$octet|172\.(1[6-9]|2[0-9]|3[01])|192\.168)\.$octet\.$octet$ ]] ||
	fail 'The test registry must use a private IPv4 address on the kind network'
registry_address="${registry_ip}:5000"
registry_config="/etc/containerd/certs.d/${registry_address}"
docker_local exec "$node" mkdir -p "$registry_config" || fail 'Could not create the test registry configuration directory'
printf 'server = "http://%s"\n' "$registry_address" |
	docker_local exec -i "$node" tee "$registry_config/hosts.toml" >/dev/null ||
	fail 'Could not configure containerd for the test registry'

# Helm can return before Crossplane registers its package APIs.
kube -n crossplane-system wait --for=condition=Available --timeout=2m deployment/crossplane >/dev/null ||
	fail 'The Crossplane control plane did not become available'
package_crds=(crd/deploymentruntimeconfigs.pkg.crossplane.io crd/providers.pkg.crossplane.io)
kube wait --for=create --timeout=2m "${package_crds[@]}" >/dev/null || fail 'The Crossplane package APIs were not created'
kube wait --for=condition=Established --timeout=2m "${package_crds[@]}" >/dev/null || fail 'The Crossplane package APIs are unavailable'
kube --request-timeout=30s apply -f "$runtime_config" >/dev/null || fail 'Could not apply the local provider runtime config'
kube --request-timeout=30s create -f - >/dev/null <<EOF || fail 'Could not create the Marketplace test Provider'
apiVersion: pkg.crossplane.io/v1
kind: Provider
metadata:
  name: provider-kagent
spec:
  package: ${registry_address}/provider-kagent-trial@${digest}
  packagePullPolicy: Always
  runtimeConfigRef:
    name: runtimeconfig-provider-kagent
EOF

if ! kube wait --for=condition=Healthy --timeout=5m provider.pkg.crossplane.io/provider-kagent >/dev/null; then
	kube --request-timeout=10s get provider.pkg.crossplane.io/provider-kagent \
		-o 'jsonpath={range .status.conditions[*]}{.type}{"="}{.reason}{"\n"}{end}' || true
	fail 'The Marketplace test Provider did not become healthy'
fi
pod=(-n crossplane-system pod -l pkg.crossplane.io/provider=provider-kagent)
kube wait --for=create --timeout=2m "${pod[@]}" >/dev/null || fail 'The provider runtime pod did not start'
kube wait --for=condition=Ready --timeout=5m "${pod[@]}" >/dev/null || fail 'The provider runtime pod did not become ready'
kube wait --for=condition=Established --timeout=1m crd/schedules.kagent.m.crossplane.io >/dev/null ||
	fail 'The Schedule CRD did not become established'
printf 'Verified the Marketplace package by digest with a healthy Provider, ready runtime pod and established Schedule CRD.\n'
