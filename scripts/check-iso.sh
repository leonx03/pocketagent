#!/usr/bin/env bash
# Check a built ISO without booting it: the Secure Boot chain is signed, and the
# pocketagent pieces and every agent from agents.list are inside.
#
#   scripts/check-iso.sh out/pocketagent-<version>-amd64.iso
#
# Needs xorriso, mtools, squashfs-tools and sbsigntool (scripts/install-build-deps.sh).
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
iso=${1:?usage: scripts/check-iso.sh ISO}
[ -f "$iso" ] || { echo "check-iso.sh: $iso not found" >&2; exit 1; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failed=0
ok() { echo "ok    $*"; }
bad() { echo "FAIL  $*"; failed=1; }

# Copy one file out of the ISO; tries each path given (case differs between builds).
iso_get() {
	local dest=$1 path
	shift
	for path in "$@"; do
		xorriso -osirrox on -indev "$iso" -extract "$path" "$dest" >/dev/null 2>&1 && return 0
	done
	return 1
}

# Copy one file out of the EFI system partition image inside the ISO.
esp_get() {
	local dest=$1 path=$2
	[ -f "$tmp/efi.img" ] || iso_get "$tmp/efi.img" /boot/grub/efi.img || return 1
	mcopy -n -i "$tmp/efi.img" "::$path" "$dest" >/dev/null 2>&1
}

signers() { sbverify --list "$1" 2>/dev/null | grep -i 'subject' || true; }

echo "== $iso ($(du -h "$iso" | cut -f1))"

# 1. Secure Boot chain: firmware -> shim (Microsoft) -> grub (Debian) -> kernel (Debian).
if iso_get "$tmp/shim.efi" /EFI/boot/bootx64.efi /EFI/BOOT/BOOTX64.EFI || esp_get "$tmp/shim.efi" /EFI/boot/bootx64.efi; then
	if signers "$tmp/shim.efi" | grep -q Microsoft; then ok "shim (bootx64.efi) is signed by Microsoft"; else bad "shim (bootx64.efi) is not signed by Microsoft"; fi
else
	bad "no bootx64.efi in the ISO or its EFI image"
fi

if iso_get "$tmp/grub.efi" /EFI/boot/grubx64.efi /EFI/BOOT/GRUBX64.EFI || esp_get "$tmp/grub.efi" /EFI/boot/grubx64.efi; then
	if signers "$tmp/grub.efi" | grep -qi debian; then ok "grub (grubx64.efi) is signed by Debian"; else bad "grub (grubx64.efi) is not signed by Debian"; fi
else
	bad "no grubx64.efi in the ISO or its EFI image"
fi

if iso_get "$tmp/vmlinuz" /live/vmlinuz; then
	if signers "$tmp/vmlinuz" | grep -qi debian; then ok "kernel (live/vmlinuz) is signed by Debian"; else bad "kernel (live/vmlinuz) is not signed by Debian"; fi
else
	bad "no live/vmlinuz in the ISO"
fi

# 2. The live system's contents.
if iso_get "$tmp/filesystem.squashfs" /live/filesystem.squashfs; then
	unsquashfs -l "$tmp/filesystem.squashfs" | sed 's|^squashfs-root||' >"$tmp/files"
	has() { if grep -qxF "$1" "$tmp/files"; then ok "$2"; else bad "$2 ($1 missing)"; fi; }
	has /usr/local/bin/pocketagent "start menu"
	has /usr/local/sbin/pa-diskguard "disk guard"
	has /etc/systemd/system/sysinit.target.wants/pocketagent-diskguard.service "disk guard enabled at boot"
	has /etc/udev/rules.d/60-pocketagent-diskguard.rules "disk guard udev rule"
	has /etc/pocketagent/AGENTS.md "agent rules"
	has /etc/skel/work/CLAUDE.md "rules in the agent's working folder"
	has /usr/local/bin/node "Node.js"
	has /usr/local/sbin/pa-inventory "machine inventory"
	has /usr/local/bin/pa-qr "sign-in link as QR code (pa-qr)"
	has /etc/pocketagent/tmux.conf "tmux setup for the agent, with the QR key"
	has /usr/bin/tmux "tmux"
	has /usr/bin/qrencode "qrencode"
	has /usr/share/consolefonts/CyrKoi-Fixed16.psf.gz "console font with half blocks, for the QR code"
	while IFS='|' read -r cmd _ label; do
		has "/usr/local/bin/$cmd" "$label"
	done < <(grep -v -e '^[[:space:]]*#' -e '^[[:space:]]*$' "$ROOT/live/config/includes.chroot/etc/pocketagent/agents.list")
	# Remote help: the SSH server is there, keys only, off at boot, and without host keys.
	has /usr/local/bin/pa-remote-help "remote help"
	has /usr/sbin/sshd "SSH server (openssh-server)"
	has /etc/ssh/sshd_config.d/pocketagent.conf "SSH settings: keys only, user agent only"
	if grep -qE '^/etc/systemd/system/[^/]+\.wants/ssh\.(service|socket)$' "$tmp/files"; then
		bad "the SSH server starts at boot"
	else
		ok "the SSH server does not start at boot"
	fi
	if grep -q '^/etc/ssh/ssh_host_' "$tmp/files"; then
		bad "SSH host keys in the image: $(grep '^/etc/ssh/ssh_host_' "$tmp/files" | tr '\n' ' ')"
	else
		ok "no SSH host keys in the image"
	fi
	# The hardware workshop: pa-workshop and the tools it drives.
	has /usr/local/sbin/pa-workshop "hardware workshop (pa-workshop)"
	has /usr/local/lib/pocketagent/workshop.py "hardware workshop (workshop.py)"
	has /usr/bin/stress-ng "stress-ng (CPU stress test)"
	has /usr/sbin/memtester "memtester (memory stress test)"
	has /usr/bin/vkmark "vkmark (graphics stress test)"
	has /usr/bin/fio "fio (disk read test)"
	has /usr/sbin/badblocks "badblocks (disk surface scan)"
	has /usr/bin/fwupdmgr "fwupd (firmware updates)"
	echo "== build-info"
	unsquashfs -cat "$tmp/filesystem.squashfs" etc/pocketagent/build-info 2>/dev/null || bad "no /etc/pocketagent/build-info"
else
	bad "no live/filesystem.squashfs in the ISO"
fi

# 3. Boot menus (live/config/bootloaders): they start on their own, with our boot options.
if iso_get "$tmp/grub.cfg" /boot/grub/grub.cfg && grep -q '^set timeout=[1-9]' "$tmp/grub.cfg" &&
	grep -q 'username=agent' "$tmp/grub.cfg" && ! grep -qE '@[A-Z_]+@' "$tmp/grub.cfg"; then
	ok "UEFI boot menu (grub) starts pocketagent on its own"
else
	bad "UEFI boot menu (boot/grub/grub.cfg): no timeout, or the entries are not filled in"
fi
if iso_get "$tmp/isolinux.cfg" /isolinux/isolinux.cfg && grep -q '^timeout [1-9]' "$tmp/isolinux.cfg" &&
	iso_get "$tmp/live.cfg" /isolinux/live.cfg && grep -q 'username=agent' "$tmp/live.cfg" &&
	! grep -qE '@[A-Z_]+@' "$tmp/live.cfg"; then
	ok "BIOS boot menu (isolinux) starts pocketagent on its own"
else
	bad "BIOS boot menu (isolinux/isolinux.cfg, live.cfg): no timeout, or the entries are not filled in"
fi

if [ "$failed" -ne 0 ]; then
	echo "check-iso.sh: some checks failed" >&2
	exit 1
fi
echo "check-iso.sh: all checks passed"
