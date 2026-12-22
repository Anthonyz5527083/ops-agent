#!/bin/sh
# Local k3d only. Never apply the optional executor or overwrite experiment inputs.
set -eu
PATH="$PATH:/usr/bin:/bin"
export PATH
cluster=k8sgpt-lab
namespace=opsdesk-lab-1223
dir=deploy/oncall
fail() { echo "$*" >&2; exit 1; }
tool() { command -v "$1" || command -v "$1.exe" || fail "Missing required tool: $1"; }
lab() { "$kubectl_bin" --context "k3d-$cluster" -n "$namespace" "$@"; }
[ -f "$dir/00-lab.yaml" ] && [ -f cmd/oncall/main.go ] || fail "Run sh deploy/oncall/start.sh from the repository root."
case "$*" in ''|--upgrade) ;; *) fail 'Usage: sh deploy/oncall/start.sh [--upgrade]' ;; esac
image=$(awk '$1=="image:" {print $2}' "$dir/10-agent.yaml")
[ "$(printf '%s\n' "$image" | wc -l)" -eq 1 ] && printf '%s\n' "$image" | grep -Eq '^opsdesk-local:[0-9]+\.[0-9]+\.[0-9]+$' || fail 'Unexpected agent image.'
kubectl_bin=$(tool kubectl)
# Resolve both tools on the same side of WSL so they read the same config.
prepare() {
    case "$kubectl_bin" in
        *.exe) k3d_bin=$(command -v k3d.exe) || fail 'Install k3d.exe alongside kubectl.exe.' ;;
        *) k3d_bin=$(command -v k3d) || fail 'Install k3d alongside kubectl.' ;;
    esac
    case "$kubectl_bin" in
        *.exe) docker_bin=$(command -v docker.exe || tool docker) ;;
        *) docker_bin=$(tool docker) ;;
    esac
    command -v go >/dev/null || fail 'Install Go 1.26+.'
    server=$("$docker_bin" version --format '{{.Server.Os}}/{{.Server.Arch}}' | tr -d '\r')
    case "$server" in linux/amd64|linux/arm64) ;; *) fail 'Start Docker with Linux amd64 or arm64 containers.' ;; esac
    arch=$(printf '%s' "$server" | cut -d/ -f2)
}

contexts=$(lab config get-contexts -o name)
if ! printf '%s\n' "$contexts" | tr -d '\r' | grep -qxF "k3d-$cluster"; then
    prepare
    clusters=$("$k3d_bin" cluster list --no-headers)
    if printf '%s\n' "$clusters" | awk '{print $1}' | grep -qxF "$cluster"; then
        fail "Found $cluster without its context. Check KUBECONFIG before retrying."
    fi
    "$k3d_bin" cluster create "$cluster" --api-port 127.0.0.1:16550 --kubeconfig-switch-context=false
fi

existing=$(lab get namespace "$namespace" --ignore-not-found -o name)
missing=''
installed=''
if [ -n "$existing" ]; then
    owner=$(lab get namespace "$namespace" -o 'jsonpath={.metadata.labels.app\.kubernetes\.io/managed-by}')
    [ "$owner" = opsdesk-lab ] || fail "Refusing to use an unrelated namespace: $namespace"
    access=$(lab get rolebinding opsdesk-lab-patch --ignore-not-found -o name)
    [ -z "$access" ] || fail 'Revoke the temporary opsdesk-lab-patch binding before starting the lab.'
    installed=$(lab get deployment opsdesk --ignore-not-found -o 'jsonpath={.spec.template.spec.containers[0].image}')
    case "$installed" in ''|"$image"|opsdesk-local:0.1.*) ;; *) fail "Unexpected deployment image: $installed" ;; esac
    for resource in configmap/opsdesk-decision configmap/opsdesk-sensors configmap/demo-settings pod/sample; do
        name=$(lab get "$resource" --ignore-not-found -o name)
        if [ -z "$name" ]; then missing="$missing $resource"; fi
    done
    if [ -n "$missing" ] && [ -n "$installed" ]; then
        fail "Existing lab is missing inputs:$missing. Inspect it before continuing."
    fi
fi
if [ "$installed" != "$image" ] || [ "$*" = --upgrade ]; then
    prepare
    mkdir -p bin
    out=$(mktemp -d bin/opsdesk.XXXXXX)
    trap 'rm -f "$out/oncall"; rmdir "$out"' EXIT
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" GOWORK=off go build -mod=readonly \
        -trimpath -buildvcs=false -ldflags="-s -w" -o "$out/oncall" ./cmd/oncall
    "$docker_bin" build --network=none --platform "linux/$arch" -f "$dir/Dockerfile" -t "$image" "$out"
    if [ -z "$installed" ]; then
        "$docker_bin" image inspect busybox:1.37.0 >/dev/null 2>&1 || "$docker_bin" pull busybox:1.37.0
        "$k3d_bin" image import "$image" busybox:1.37.0 -c "$cluster" --mode direct
    else
        "$k3d_bin" image import "$image" -c "$cluster" --mode direct
    fi
    if [ -z "$existing" ]; then
        lab create -f "$dir/00-lab.yaml"
    else
        # Resume a partial initial create. The manifest has one resource per document.
        for resource in $missing; do
            awk -v target="$resource" '
                /^---/ {if (selected) print doc; selected=0; doc=""; next}
                {doc=doc $0 "\n"}
                /^kind: / {kind=tolower($2)}
                /^  name: / && kind "/" $2==target {selected=1}
                END {if(selected) print doc}
            ' "$dir/00-lab.yaml" | lab create -f -
        done
    fi
    lab apply -f "$dir/10-agent.yaml"
    if [ "$installed" = "$image" ]; then lab rollout restart deployment/opsdesk; fi
else
    echo "Reusing $namespace. Existing resources and case history are unchanged."
fi
lab rollout status deployment/opsdesk --timeout=120s
echo "Ops Agent  http://127.0.0.1:18090  (Ctrl+C to stop forwarding)"
lab port-forward --address 127.0.0.1 deployment/opsdesk 18090:8090
