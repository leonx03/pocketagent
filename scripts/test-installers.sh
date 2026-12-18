#!/usr/bin/env bash
# Test `pocketagent-setup installers` (decision 0007) end to end on an image file that
# looks like a written and laid-out stick: put a small Linux ISO and a small Windows ISO in
# their slots, check what lands where, and that the vault and the image stay untouched.
# Nothing is downloaded: the ISOs are made here, and the route used is `installers add`.
#
#   sudo scripts/test-installers.sh
#
# Needs root (loop devices), Go, python3, util-linux (losetup, partx, script), dosfstools,
# exfatprogs, xorriso and wimtools. Writes only to files in a temporary folder.
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
[ "$(id -u)" -eq 0 ] || { echo "test-installers.sh: run as root (loop devices)" >&2; exit 1; }

tmp=$(mktemp -d /var/tmp/pocketagent-installers.XXXXXX)
loop=
nodes=
cleanup() {
	[ -n "$nodes" ] && kill "$nodes" 2>/dev/null
	for m in "$tmp"/mnt/* /run/pocketagent/volumes/* /run/pocketagent/data; do
		mountpoint -q "$m" 2>/dev/null && umount "$m"
	done
	mountpoint -q "$tmp/stick" && umount "$tmp/stick"
	[ -n "$loop" ] && losetup -d "$loop"
	rm -rf "$tmp"
}
trap cleanup EXIT
fail() { echo "FAIL  $*" >&2; exit 1; }
ok() { echo "ok    $*"; }

(cd "$ROOT/setup" && go build -o "$tmp/pocketagent-setup" .)
setup=$tmp/pocketagent-setup

# A 64 GB stick as scripts/test-layout.sh makes it: the hybrid ISO's MBR, the ISO 9660
# volume descriptor and a FAT32 POCKETAGENT partition.
img=$tmp/stick.img
truncate -s 64000000000 "$img"
python3 - "$img" <<'EOF'
import struct, sys
def entry(boot, typ, start, size):
    return bytes([boot, 0xfe, 0xff, 0xff, typ, 0xfe, 0xff, 0xff]) + struct.pack('<II', start, size)
with open(sys.argv[1], 'r+b') as f:
    s0 = bytearray(512)
    s0[0:9] = b'boot code'
    s0[446:510] = entry(0x80, 0x00, 64, 3424256) + entry(0, 0xef, 1000, 8000) + entry(0, 0x0c, 3424320, 524288) + bytes(16)
    s0[510:512] = b'\x55\xaa'
    f.seek(0); f.write(s0)
    pvd = bytearray(2048); pvd[0] = 1; pvd[1:6] = b'CD001'; pvd[40:72] = b'POCKETAGENT'.ljust(32)
    f.seek(32768); f.write(pvd)
EOF
mkfs.fat -F 32 -s 1 -n POCKETAGENT --offset=3424320 "$img" 262144 >/dev/null 2>&1
dd if="$img" of="$tmp/sector0.orig" bs=512 count=1 status=none

loop=$(losetup -P --show -f "$img")
name=$(basename "$loop")
# Without udev (a container), make the partitions' device nodes while the test runs.
if [ ! -d /run/udev ]; then
	(
		while :; do
			for sys in /sys/class/block/"$name"p*; do
				[ -e "$sys/dev" ] || continue
				dev=/dev/$(basename "$sys")
				[ -b "$dev" ] || mknod "$dev" b "$(cut -d: -f1 "$sys/dev")" "$(cut -d: -f2 "$sys/dev")" 2>/dev/null || true
			done
			sleep 0.1
		done
	) &
	nodes=$!
fi
[ -e "/sys/class/block/${name}p3" ] || partx -a "$loop" 2>/dev/null || true
sleep 0.5
mkdir -p "$tmp/stick" "$tmp/mnt"
mount "${loop}p3" "$tmp/stick"
echo "test" >"$tmp/stick/POCKETAGENT.txt"
mkdir -p "$tmp/stick/vault/secrets"
head -c 4096 /dev/urandom >"$tmp/stick/vault/identity.age"
vault_sum() { (cd "$tmp/stick/vault" && find . -type f -print0 | sort -z | xargs -0 sha256sum); }
before=$(vault_sum)

export POCKETAGENT_TEST_LOOP=1
printf '%s\n' "$name" | script -qec "$setup layout --stick $tmp/stick" /dev/null >/dev/null
udevadm settle 2>/dev/null || true
sleep 0.5
ok "stick laid out"

# A UEFI boot loader stand-in: a PE file whose certificate table names a CA.
fake_efi() {
	python3 - "$1" "$2" <<'EOF'
import struct, sys
blob = sys.argv[2].encode()
pe = bytearray(0x200)
pe[0:2] = b'MZ'; struct.pack_into('<I', pe, 0x3c, 0x80); pe[0x80:0x84] = b'PE\0\0'
opt = 0x80 + 24; struct.pack_into('<H', pe, opt, 0x20b)
struct.pack_into('<II', pe, opt + 112 + 32, len(pe), len(blob))
open(sys.argv[1], 'wb').write(bytes(pe) + blob)
EOF
}

# 1. A Linux ISO, signed through Microsoft's third-party CA as a shim is.
mkdir -p "$tmp/linux/EFI/BOOT" "$tmp/linux/casper" "$tmp/linux/.disk"
fake_efi "$tmp/linux/EFI/BOOT/BOOTX64.EFI" "Microsoft Corporation UEFI CA 2011"
head -c 3000000 /dev/urandom >"$tmp/linux/casper/filesystem.squashfs"
echo "Fake Linux" >"$tmp/linux/.disk/info"
xorriso -as mkisofs -quiet -R -J -V FAKELINUX -o "$tmp/fake-linux.iso" "$tmp/linux"
sum=$(sha256sum "$tmp/fake-linux.iso" | cut -d' ' -f1)

# A wrong checksum: refused, nothing written.
if "$setup" installers add fakelinux "$tmp/fake-linux.iso" --sha256 "${sum//?/0}" --stick "$tmp/stick" >"$tmp/out" 2>&1; then
	fail "an ISO with the wrong checksum was accepted"
fi
grep -q "not the file" "$tmp/out" || fail "no clear message for a wrong checksum: $(cat "$tmp/out")"
ok "wrong checksum refused"

"$setup" installers add fakelinux "$tmp/fake-linux.iso" --sha256 "$sum" --stick "$tmp/stick" </dev/null
"$setup" installers check --stick "$tmp/stick" </dev/null

# Look at the partitions with our own mounts.
look() {
	local n=$1 dir=$tmp/mnt/p$1
	mkdir -p "$dir"
	mountpoint -q "$dir" || mount -o ro "${loop}p$n" "$dir"
	echo "$dir"
}
umount /run/pocketagent/volumes/* /run/pocketagent/data 2>/dev/null || true
l1=$(look 6)
grep -qx "name=fakelinux" "$l1/PA-INSTALLER.txt" || fail "PA-LINUX1 has no manifest for fakelinux"
grep -qx "secure_boot=yes" "$l1/PA-INSTALLER.txt" || fail "the shim stand-in was not recognised as signed"
grep -q 'set pa_secure_boot=yes' "$l1/pa-installer.cfg" || fail "no grub file in PA-LINUX1"
cmp -s "$l1/casper/filesystem.squashfs" "$tmp/linux/casper/filesystem.squashfs" || fail "the ISO's files were not copied"
ok "PA-LINUX1 holds the Linux ISO's files, manifest and grub file"
data=$(look 9)
[ -f "$data/isos/fake-linux.iso" ] || fail "the ISO is not on PA-DATA"
grep -q "$sum" "$data/isos/fake-linux.iso.sha256" || fail "the checksum is not on PA-DATA"
ok "PA-DATA keeps the ISO and its checksum"
umount "$tmp"/mnt/* 2>/dev/null || true

# 2. A Windows ISO: install.wim is split (forced here, it is small), the loader names
# Microsoft's 2023 Windows CA.
mkdir -p "$tmp/win/efi/boot" "$tmp/win/sources" "$tmp/wimsrc"
fake_efi "$tmp/win/efi/boot/bootx64.efi" "Windows UEFI CA 2023"
head -c 2000000 /dev/urandom >"$tmp/wimsrc/payload"
wimlib-imagex capture "$tmp/wimsrc" "$tmp/win/sources/install.wim" "Test" >/dev/null
echo "setup" >"$tmp/win/setup.exe"
xorriso -as mkisofs -quiet -R -J -V FAKEWIN -o "$tmp/fake-win.iso" "$tmp/win"
wsum=$(sha256sum "$tmp/fake-win.iso" | cut -d' ' -f1)
POCKETAGENT_TEST_SPLIT=1 "$setup" installers add windows "$tmp/fake-win.iso" --sha256 "$wsum" --stick "$tmp/stick" </dev/null
umount /run/pocketagent/volumes/* /run/pocketagent/data 2>/dev/null || true
w=$(look 5)
[ -f "$w/sources/install.swm" ] || fail "install.wim was not split into install.swm"
[ ! -e "$w/sources/install.wim" ] || fail "install.wim was copied as well as split"
grep -qx "name=windows" "$w/PA-INSTALLER.txt" || fail "PA-WINDOWS has no manifest"
grep -q "Windows UEFI CA 2023" "$w/PA-INSTALLER.txt" || fail "the boot loader's CA is not recorded"
ok "PA-WINDOWS holds the Windows files with install.wim split"
umount "$tmp"/mnt/* 2>/dev/null || true

# 3. The same Linux ISO again picks the slot it is already in, and without a person to say
# yes it does not replace it. The vault and the image are as they were.
if "$setup" installers add fakelinux "$tmp/fake-linux.iso" --sha256 "$sum" --stick "$tmp/stick" </dev/null >"$tmp/out" 2>&1; then
	fail "a filled slot was replaced without a yes"
fi
grep -q "not changed" "$tmp/out" || fail "unexpected answer on a second run: $(cat "$tmp/out")"
umount /run/pocketagent/volumes/* /run/pocketagent/data 2>/dev/null || true
l2=$(look 7)
[ ! -e "$l2/PA-INSTALLER.txt" ] || fail "a second copy went to PA-LINUX2"
ok "a second run does not take another slot"
cmp -n 494 "$tmp/sector0.orig" "$loop" || fail "boot code or slots 1 to 3 changed"
[ "$(vault_sum)" = "$before" ] || fail "the vault changed"
ok "image slots and vault unchanged"

echo "test-installers.sh: all checks passed"
