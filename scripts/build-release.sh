#!/usr/bin/env bash
# Builds the release executables of netmap into a folder.
#
#   scripts/build-release.sh <version> [out-dir]
#
# Builds the web interface first, so that the executables embed it rather
# than the placeholder, then netmap-linux-amd64 and netmap-linux-arm64 with
# the version set, and SHA256SUMS over both. out-dir defaults to dist.
set -euo pipefail
version=${1:?usage: scripts/build-release.sh <version> [out-dir]}
out=${2:-dist}
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)

(cd "$root/web" && npm ci && npm run build)
test -s "$root/web/dist/app/index.html"

cd "$root"
for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=$version" \
    -o "$out/netmap-linux-$arch" ./cmd/netmap
done
(cd "$out" && sha256sum netmap-linux-amd64 netmap-linux-arm64 > SHA256SUMS)
