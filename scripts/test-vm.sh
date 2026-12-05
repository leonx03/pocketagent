#!/usr/bin/env bash
# Boot an ISO in QEMU the way a typical PC would: UEFI, Secure Boot on with Microsoft's
# keys enrolled, the image attached as a USB stick.
#
#   scripts/test-vm.sh ISO [--no-secure-boot] [--bios] [--disk]
#
#   --no-secure-boot  UEFI without Secure Boot
#   --bios            legacy BIOS boot instead of UEFI
#   --disk            add an empty 8 GiB disk, to try the disk guard on
#
# Needs qemu-system-x86 and ovmf (Debian/Ubuntu package names). Uses KVM when it can.
set -euo pipefail

iso=${1:?usage: scripts/test-vm.sh ISO [--no-secure-boot] [--bios] [--disk]}
shift
secure=1 bios=0 disk=0
for arg in "$@"; do
	case $arg in
		--no-secure-boot) secure=0 ;;
		--bios) bios=1 ;;
		--disk) disk=1 ;;
		*) echo "test-vm.sh: unknown option $arg" >&2; exit 2 ;;
	esac
done

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

first() { local f; for f in "$@"; do [ -f "$f" ] && { echo "$f"; return 0; }; done; return 1; }

args=(-m 4096 -smp 2 -nic "user,model=virtio-net-pci")
if [ -w /dev/kvm ]; then args+=(-enable-kvm -cpu host); else args+=(-cpu max); fi

# The image as a USB stick, read-only so a test run cannot change it.
args+=(-device qemu-xhci -drive "file=$iso,format=raw,if=none,id=stick,readonly=on" -device "usb-storage,drive=stick,bootindex=0")

if [ "$disk" -eq 1 ]; then
	qemu-img create -q -f qcow2 "$tmp/disk.qcow2" 8G
	args+=(-drive "file=$tmp/disk.qcow2,if=virtio")
fi

if [ "$bios" -eq 1 ]; then
	args+=(-machine q35)
else
	if [ "$secure" -eq 1 ]; then
		code=$(first /usr/share/OVMF/OVMF_CODE_4M.secboot.fd /usr/share/OVMF/OVMF_CODE.secboot.fd) ||
			{ echo "test-vm.sh: no Secure Boot OVMF firmware; install the ovmf package" >&2; exit 1; }
		vars=$(first /usr/share/OVMF/OVMF_VARS_4M.ms.fd /usr/share/OVMF/OVMF_VARS.ms.fd) ||
			{ echo "test-vm.sh: no OVMF variables with Microsoft keys; install the ovmf package" >&2; exit 1; }
		args+=(-machine "q35,smm=on" -global "driver=cfi.pflash01,property=secure,value=on")
	else
		code=$(first /usr/share/OVMF/OVMF_CODE_4M.fd /usr/share/OVMF/OVMF_CODE.fd) ||
			{ echo "test-vm.sh: no OVMF firmware; install the ovmf package" >&2; exit 1; }
		vars=$(first /usr/share/OVMF/OVMF_VARS_4M.fd /usr/share/OVMF/OVMF_VARS.fd) ||
			{ echo "test-vm.sh: no OVMF variables; install the ovmf package" >&2; exit 1; }
		args+=(-machine q35)
	fi
	cp "$vars" "$tmp/vars.fd"
	args+=(-drive "if=pflash,format=raw,unit=0,file=$code,readonly=on" -drive "if=pflash,format=raw,unit=1,file=$tmp/vars.fd")
fi

if [ "$bios" -eq 1 ]; then mode="legacy BIOS"; elif [ "$secure" -eq 1 ]; then mode="UEFI, Secure Boot on"; else mode="UEFI, Secure Boot off"; fi
echo "test-vm.sh: booting $iso ($mode)"
echo "test-vm.sh: in the menu, 'Show the disks' should list the VM's disks as read-only; 'pocketagent status' in a shell shows Secure Boot."
qemu-system-x86_64 "${args[@]}"
