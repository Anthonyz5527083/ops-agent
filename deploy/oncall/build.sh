#!/bin/sh
# Run from the self-contained Go module root. Choose an empty build directory.
set -eu
out=${1:-build-local}
test -f cmd/oncall/main.go && test -f deploy/oncall/Dockerfile || { echo 'Run from module root' >&2; exit 1; }
mkdir "$out"
mkdir "$out/image"
export CGO_ENABLED=0 GOWORK=off
go test -mod=readonly -count=1 ./...
go vet -mod=readonly ./...
GOOS=linux GOARCH=amd64 go build -mod=readonly -trimpath -buildvcs=false -ldflags='-s -w' -o "$out/image/oncall" ./cmd/oncall
cp deploy/oncall/Dockerfile "$out/image/"
go build -mod=readonly -trimpath -buildvcs=false -ldflags='-s -w' -o "$out/metrics-bridge" ./cmd/metrics-bridge
"$out/metrics-bridge" -map cmd/metrics-bridge/testdata/bindings.json -input cmd/metrics-bridge/testdata/matrix.json -at 2026-12-22T18:22:01Z
echo "Build complete: $out/image"
