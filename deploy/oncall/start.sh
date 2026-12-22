#!/bin/sh
# Run from the repository root. Reruns only open the existing desk.
set -eu

cluster=k8sgpt-lab
namespace=opsdesk-lab-1223
image=opsdesk-local:0.1.1
dir=deploy/oncall

# WSL can also use Windows tools when the checkout is on a mounted drive.
tool() {
    command -v "$1" || command -v "$1.exe" || {
        echo "Missing required tool: $1" >&2
        return 1
    }
}

kubectl_bin=$(tool kubectl)
lab() {
    "$kubectl_bin" --context "k3d-$cluster" -n "$namespace" "$@"
}

if [ ! -f "$dir/00-lab.yaml" ] || [ ! -f cmd/oncall/main.go ]; then
    echo "Run sh deploy/oncall/start.sh from the ops-agent root." >&2
    exit 1
fi

existing=$(lab get namespace "$namespace" --ignore-not-found -o name)
if [ -z "$existing" ]; then
    # Build and load both images before creating the deliberately broken sample.
    k3d_bin=$(tool k3d)
    docker_bin=$(tool docker)
    mkdir -p bin
    out=$(mktemp -d bin/opsdesk.XXXXXX)
    trap 'rm -f "$out/oncall"; rmdir "$out"' EXIT
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOWORK=off go build -mod=readonly \
        -trimpath -buildvcs=false -ldflags="-s -w" -o "$out/oncall" ./cmd/oncall
    "$docker_bin" build --network=none -f "$dir/Dockerfile" -t "$image" "$out"
    "$docker_bin" image inspect busybox:1.37.0 >/dev/null 2>&1 || "$docker_bin" pull busybox:1.37.0
    "$k3d_bin" image import "$image" busybox:1.37.0 -c "$cluster" --mode direct
    lab create -f "$dir/00-lab.yaml"
    lab create -f "$dir/10-agent.yaml"
else
    owner=$(lab get namespace "$namespace" -o 'jsonpath={.metadata.labels.app\.kubernetes\.io/managed-by}')
    if [ "$owner" != opsdesk-lab ]; then
        echo "Refusing to use an unrelated namespace: $namespace" >&2
        exit 1
    fi
    echo "Reusing $namespace. Existing resources and case history are unchanged."
fi

lab rollout status deployment/opsdesk --timeout=120s
echo "Ops Agent  http://127.0.0.1:18090  (Ctrl+C to stop forwarding)"
lab port-forward --address 127.0.0.1 deployment/opsdesk 18090:8090
