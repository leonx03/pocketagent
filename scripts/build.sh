#!/usr/bin/env bash
# Build the pocketagent ISO.
#
#   scripts/build.sh              on Debian 13 with live-build (scripts/install-build-deps.sh); uses sudo
#   scripts/build.sh --container  anywhere with Docker or Podman: builds inside debian:trixie
#
# Output: out/pocketagent-<version>-amd64.iso, its .sha256 and build.log. The ISO carries an
# appended FAT32 partition POCKETAGENT with pocketagent-setup (decision 0002); that needs
# setup/dist from scripts/build-setup.sh, which this script runs first when Go is installed.
# Environment: POCKETAGENT_VERSION (default: the VERSION file plus POCKETAGENT_VERSION_SUFFIX), POCKETAGENT_OUT (default: out/),
# POCKETAGENT_WORK (scratch directory, default: /var/tmp/pocketagent-build; it is wiped first).
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
VERSION=${POCKETAGENT_VERSION:-$(cat "$ROOT/VERSION")${POCKETAGENT_VERSION_SUFFIX:-}}
OUT=${POCKETAGENT_OUT:-$ROOT/out}
WORK=${POCKETAGENT_WORK:-/var/tmp/pocketagent-build}

DIST=$ROOT/setup/dist

die() { echo "build.sh: $*" >&2; exit 1; }

# pocketagent-setup, built outside the container and before sudo: Debian's Go is too old.
if { [ ! -x "$DIST/pocketagent-setup-linux-amd64" ] || [ ! -x "$DIST/pa-menu-linux-amd64" ]; } && command -v go >/dev/null; then
	bash "$ROOT/scripts/build-setup.sh"
fi
[ -x "$DIST/pocketagent-setup-linux-amd64" ] && [ -x "$DIST/pa-menu-linux-amd64" ] ||
	die "setup/dist is empty or old: run scripts/build-setup.sh first (needs Go, see setup/go.mod); CI builds it in its setup job"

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
install -D -m 0755 "$DIST/pocketagent-setup-linux-amd64" "$WORK/config/includes.chroot/usr/local/bin/pocketagent-setup"
install -D -m 0755 "$DIST/pa-menu-linux-amd64" "$WORK/config/includes.chroot/usr/local/bin/pa-menu"

cd "$WORK"
lb config
lb build 2>&1 | tee "$OUT/build.log"

iso="$WORK/live-image-amd64.hybrid.iso"
[ -f "$iso" ] || die "no ISO came out; see $OUT/build.log"

# The POCKETAGENT partition (decision 0002): FAT32, appended after the ISO image, so
# Windows, macOS and Linux show it as a drive. It holds pocketagent-setup and, once set
# up, the encrypted vault. The image itself never holds a vault.
part=$WORK/pocketagent-partition.img
rm -f "$part"
truncate -s 256M "$part"
mkfs.fat -F 32 -s 1 -n POCKETAGENT "$part" >/dev/null
# Everything in stick/: POCKETAGENT.txt, and the setup skill for an agent on your own
# computer (AGENTS.md, CLAUDE.md, GEMINI.md, .claude/skills/pocketagent-setup/).
mcopy -s -i "$part" "$ROOT"/stick/* "$ROOT"/stick/.claude ::/
mmd -i "$part" ::/setup
mcopy -i "$part" "$DIST"/pocketagent-setup-* ::/setup/
# The Windows debloat script, run inside an installed Windows (debloat/README.txt).
mmd -i "$part" ::/debloat
mcopy -i "$part" "$ROOT/debloat/README.txt" "$ROOT/debloat/Start-Debloat.cmd" "$ROOT/debloat/pocketagent-debloat.ps1" ::/debloat/
# The first MBR slot the boot setup leaves free; the replayed boot setup keeps the rest.
used=$(bash "$ROOT/scripts/mbr-partitions.sh" "$iso" | awk '{print $1}')
num=
for n in 3 4; do
	if ! grep -qx "$n" <<<"$used"; then num=$n; break; fi
done
[ -n "$num" ] || die "no free MBR slot for the POCKETAGENT partition (used: ${used//$'\n'/ })"
xorriso -indev "$iso" -outdev "$iso.part" -boot_image any replay \
	-append_partition "$num" 0x0c "$part" 2>&1 | tee -a "$OUT/build.log"
[ -s "$iso.part" ] || die "xorriso did not write the image with the POCKETAGENT partition"
mv "$iso.part" "$iso"
name="pocketagent-$VERSION-amd64.iso"
mv "$iso" "$OUT/$name"
(cd "$OUT" && sha256sum "$name" >"$name.sha256")
echo "build.sh: $OUT/$name ($(du -h "$OUT/$name" | cut -f1))"
