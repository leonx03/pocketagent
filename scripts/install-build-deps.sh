#!/usr/bin/env bash
# Install what scripts/build.sh and scripts/check-iso.sh need, on Debian 13 (trixie).
set -euo pipefail

SUDO=
[ "$(id -u)" -eq 0 ] || SUDO=sudo

$SUDO apt-get update
$SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
	live-build debootstrap ca-certificates git \
	apt-utils bzip2 cpio file rsync wget xz-utils \
	dosfstools mtools squashfs-tools xorriso \
	sbsigntool
