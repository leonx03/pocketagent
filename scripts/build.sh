#!/usr/bin/env bash
# Build the pocketagent ISO.
#
#   scripts/build.sh              on Debian 13 with live-build (scripts/install-build-deps.sh); uses sudo
#   scripts/build.sh --container  anywhere with Docker or Podman: builds inside debian:trixie
#
# Output: out/pocketagent-<version>-amd64.iso, its .sha256 and build.log.
# Environment: POCKETAGENT_VERSION (default: the VERSION file plus POCKETAGENT_VERSION_SUFFIX), POCKETAGENT_OUT (default: out/),
# POCKETAGENT_WORK (scratch directory, default: /var/tmp/pocketagent-build; it is wiped first).
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
VERSION=${POCKETAGENT_VERSION:-$(cat "$ROOT/VERSION")${POCKETAGENT_VERSION_SUFFIX:-}}
OUT=${POCKETAGENT_OUT:-$ROOT/out}
WORK=${POCKETAGENT_WORK:-/var/tmp/pocketagent-build}

die() { echo "build.sh: $*" >&2; exit 1; }

if [ "${1:-}" = --container ]; then
	engine=$(command -v podman || command -v docker || true)
	[ -n "$engine" ] || die "--container needs docker or podman"
	# The build runs in the container's own filesystem; only out/ lands in the checkout.
	exec "$engine" run --rm --privileged \
		-v "$ROOT:/src" -w /src \
		-e POCKETAGENT_VERSION="$VERSION" \
		debian:trixie \
		bash -c 'bash scripts/install-build-deps.sh && bash scripts/build.sh'
fi

if [ "$(id -u)" -ne 0 ]; then
	exec sudo --preserve-env=POCKETAGENT_VERSION,POCKETAGENT_OUT,POCKETAGENT_WORK bash "$0" "$@"
fi
command -v lb >/dev/null || die "live-build is missing; run scripts/install-build-deps.sh"
case $WORK in /var/tmp/?* | /tmp/?* | /build/?* | /srv/?*) ;; *) die "refusing to wipe POCKETAGENT_WORK=$WORK; use a directory under /var/tmp, /tmp, /build or /srv" ;; esac

# live-build writes into its config directory, so it builds in a scratch copy.
# A failed earlier build can leave proc/sys mounted in the chroot: lb clean unmounts first.
if [ -d "$WORK" ]; then (cd "$WORK" && lb clean --purge >/dev/null 2>&1) || true; fi
rm -rf --one-file-system "$WORK"
mkdir -p "$WORK" "$OUT"
cp -a "$ROOT/live/." "$WORK/"
# A checkout on Windows can lose the executable bit; lb skips auto/ scripts without it.
chmod 0755 "$WORK"/auto/* "$WORK"/config/hooks/normal/*.hook.chroot

cd "$WORK"
lb config
lb build 2>&1 | tee "$OUT/build.log"

iso="$WORK/live-image-amd64.hybrid.iso"
[ -f "$iso" ] || die "no ISO came out; see $OUT/build.log"
name="pocketagent-$VERSION-amd64.iso"
mv "$iso" "$OUT/$name"
(cd "$OUT" && sha256sum "$name" >"$name.sha256")
echo "build.sh: $OUT/$name ($(du -h "$OUT/$name" | cut -f1))"
