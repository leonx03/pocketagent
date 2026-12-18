#!/usr/bin/env bash
# Test `pocketagent-setup layout` (decision 0003) end to end on an image file that looks
# like a written stick: lay it out, check that the vault is untouched, "rewrite the image"
# (sector 0 back as it was) and let the tool restore the table.
#
#   sudo scripts/test-layout.sh
#
# Needs root (loop devices), Go, python3, util-linux (losetup, partx, sfdisk, script),
# dosfstools and exfatprogs. Writes only to a sparse file in a temporary folder.
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
[ "$(id -u)" -eq 0 ] || { echo "test-layout.sh: run as root (loop devices)" >&2; exit 1; }

tmp=$(mktemp -d /var/tmp/pocketagent-layout.XXXXXX)
loop=
nodes=
cleanup() {
	[ -n "$nodes" ] && kill "$nodes" 2>/dev/null
	mountpoint -q "$tmp/stick" && umount "$tmp/stick"
	[ -n "$loop" ] && losetup -d "$loop"
	rm -rf "$tmp"
}
trap cleanup EXIT
fail() { echo "FAIL  $*" >&2; exit 1; }
ok() { echo "ok    $*"; }

(cd "$ROOT/setup" && go build -o "$tmp/pocketagent-setup" .)

# A 64 GB stick: the hybrid ISO's MBR (slot 1 the ISO, slot 2 its EFI partition, slot 3
# POCKETAGENT), the ISO 9660 volume descriptor, and a real FAT32 POCKETAGENT partition.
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
# Without udev (a container), nobody makes the partitions' device nodes: make them here
# while the test runs, from what the kernel lists in /sys.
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
# Some kernels do not scan a loop device's table on their own. Slot 2 lies inside slot 1,
# as on every hybrid ISO, and the kernel refuses to add it: harmless here.
[ -e "/sys/class/block/${name}p3" ] || partx -a "$loop" 2>/dev/null || true
sleep 0.5
mkdir -p "$tmp/stick"
mount "${loop}p3" "$tmp/stick"
echo "test" >"$tmp/stick/POCKETAGENT.txt"
mkdir -p "$tmp/stick/vault/secrets"
head -c 4096 /dev/urandom >"$tmp/stick/vault/identity.age"
head -c 512 /dev/urandom >"$tmp/stick/vault/secrets/claude.age"
vault_sum() { (cd "$tmp/stick/vault" && find . -type f -print0 | sort -z | xargs -0 sha256sum); }
before=$(vault_sum)

# Labels straight from the partitions (blkid -p): lsblk needs udev, which a container lacks.
pa_labels() {
	local n
	for n in 5 6 7 8 9; do blkid -p -s LABEL -o value "${loop}p$n" 2>/dev/null || true; done | tr '\n' ' '
}

layout() {
	# The tool asks the person to type the disk's name, on a terminal: script(1) gives it one.
	printf '%s\n' "$name" | POCKETAGENT_TEST_LOOP=1 script -qec "$tmp/pocketagent-setup layout --stick $tmp/stick" /dev/null
}

# 1. The layout.
layout
udevadm settle 2>/dev/null || true
labels=$(pa_labels)
[ "$labels" = "PA-WINDOWS PA-LINUX1 PA-LINUX2 PA-LINUX3 PA-DATA " ] || fail "labels after layout: $labels"
ok "layout: $labels"
[ "$(blkid -p -s TYPE -o value "${loop}p9")" = exfat ] || fail "PA-DATA is not exFAT"
ok "PA-DATA is exFAT"
start=$(sfdisk -d "$loop" | awk -F'[=,]' '/p4 :/ { gsub(/ /, "", $2); print $2 }')
[ "$start" = 16777216 ] || fail "the extended partition starts at sector $start, not at 8 GiB"
ok "extended partition at 8 GiB"
cmp -n 494 "$tmp/sector0.orig" "$loop" || fail "boot code or slots 1 to 3 changed"
ok "boot code and slots 1 to 3 unchanged"
[ "$(vault_sum)" = "$before" ] || fail "the vault changed"
ok "vault unchanged"

# 2. Running it again changes nothing.
layout | grep -q "already divided" || fail "a second run did not see the layout"
ok "a second run sees the layout and stops"

# 3. The image is written again: sector 0 as the image has it, slot 4 empty.
dd if="$tmp/sector0.orig" of="$loop" bs=512 count=1 conv=notrunc,fsync status=none
partx -d --nr 4: "$loop" 2>/dev/null || true
layout | grep -q "Done" || fail "the tool did not restore the table"
udevadm settle 2>/dev/null || true
labels=$(pa_labels)
[ "$labels" = "PA-WINDOWS PA-LINUX1 PA-LINUX2 PA-LINUX3 PA-DATA " ] || fail "labels after restore: $labels"
ok "restored after an image rewrite: $labels"
[ "$(vault_sum)" = "$before" ] || fail "the vault changed"
ok "vault unchanged"

echo "test-layout.sh: all checks passed"
