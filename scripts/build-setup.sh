#!/usr/bin/env bash
# Build pocketagent-setup (setup/, Go) for every system the stick's POCKETAGENT drive serves.
#
#   scripts/build-setup.sh     needs Go at the version in setup/go.mod or newer
#
# Output: setup/dist/pocketagent-setup-{linux-amd64,macos-amd64,macos-arm64,windows-amd64.exe}
# and setup/dist/pa-menu-linux-amd64, the start menu's screen (setup/menu, decision 0010).
# scripts/build.sh puts the Linux ones in the live system and pocketagent-setup-* on the partition.
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
VERSION=${POCKETAGENT_VERSION:-$(cat "$ROOT/VERSION")}
command -v go >/dev/null || { echo "build-setup.sh: Go is missing; see setup/go.mod for the version" >&2; exit 1; }

cd "$ROOT/setup"
mkdir -p dist
for target in linux/amd64 darwin/amd64 darwin/arm64 windows/amd64; do
	os=${target%/*} arch=${target#*/}
	name=pocketagent-setup-${os/darwin/macos}-$arch
	[ "$os" = windows ] && name=$name.exe
	# Static, reproducible: no cgo, no local paths, no build id.
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false \
		-ldflags "-s -w -buildid= -X main.version=$VERSION" -o "dist/$name" .
	echo "build-setup.sh: setup/dist/$name"
done
# The start menu's screen runs only on the stick.
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false \
	-ldflags "-s -w -buildid= -X main.version=$VERSION" -o dist/pa-menu-linux-amd64 ./menu
echo "build-setup.sh: setup/dist/pa-menu-linux-amd64"
