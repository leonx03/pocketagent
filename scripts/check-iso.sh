#!/usr/bin/env bash
# Check a built ISO without booting it: the Secure Boot chain is signed, the pocketagent
# pieces and every agent from agents.list are inside, the POCKETAGENT partition is there, and
# the stick layout of decision 0003 has room.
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
	if grep -q Microsoft <<<"$(signers "$tmp/shim.efi")"; then ok "shim (bootx64.efi) is signed by Microsoft"; else bad "shim (bootx64.efi) is not signed by Microsoft"; fi
else
	bad "no bootx64.efi in the ISO or its EFI image"
fi

if iso_get "$tmp/grub.efi" /EFI/boot/grubx64.efi /EFI/BOOT/GRUBX64.EFI || esp_get "$tmp/grub.efi" /EFI/boot/grubx64.efi; then
	if grep -qi debian <<<"$(signers "$tmp/grub.efi")"; then ok "grub (grubx64.efi) is signed by Debian"; else bad "grub (grubx64.efi) is not signed by Debian"; fi
else
	bad "no grubx64.efi in the ISO or its EFI image"
fi

if iso_get "$tmp/vmlinuz" /live/vmlinuz; then
	if grep -qi debian <<<"$(signers "$tmp/vmlinuz")"; then ok "kernel (live/vmlinuz) is signed by Debian"; else bad "kernel (live/vmlinuz) is not signed by Debian"; fi
else
	bad "no live/vmlinuz in the ISO"
fi

# 2. The live system's contents.
if iso_get "$tmp/filesystem.squashfs" /live/filesystem.squashfs; then
	unsquashfs -l "$tmp/filesystem.squashfs" | sed 's|^squashfs-root||' >"$tmp/files"
	has() { if grep -qxF "$1" "$tmp/files"; then ok "$2"; else bad "$2 ($1 missing)"; fi; }
	has /usr/local/bin/pocketagent "start menu"
	has /usr/local/bin/pa-menu "start menu's screen (pa-menu)"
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
	has /usr/local/bin/pa-vault "vault menu (pa-vault)"
	has /usr/local/bin/pocketagent-setup "vault tool (pocketagent-setup)"
	has /usr/local/bin/pa-layout "stick layout (pa-layout)"
	# The local model (decision 0008): llama.cpp with Vulkan, the drivers, no model, no CUDA.
	has /usr/local/bin/pa-model "local model menu (pa-model)"
	has /opt/llama.cpp/llama-server "llama-server (llama.cpp)"
	has /opt/llama.cpp/libggml-vulkan.so "llama.cpp's Vulkan backend"
	has /usr/local/bin/llama-server "llama-server on the PATH"
	has /etc/systemd/system/pocketagent-llama.service "local model service"
	has /etc/modprobe.d/pocketagent-nouveau.conf "nouveau with GSP firmware on Turing and Ampere"
	has /usr/bin/vulkaninfo "vulkaninfo"
	for icd in radeon intel nouveau; do
		if grep -qE "^/usr/share/vulkan/icd.d/${icd}_icd\.(x86_64\.)?json$" "$tmp/files"; then
			ok "Vulkan driver: $icd"
		else
			bad "Vulkan driver: $icd (no /usr/share/vulkan/icd.d/${icd}_icd.*.json)"
		fi
	done
	if grep -qE '^(/usr)?/lib/firmware/nvidia/(tu1|ga1|ad1)[0-9a-z]*/gsp/' "$tmp/files"; then
		ok "NVIDIA GSP firmware for nouveau (Turing, Ampere, Ada)"
	else
		bad "no NVIDIA GSP firmware under /usr/lib/firmware/nvidia/*/gsp/: NVIDIA cards would crawl"
	fi
	has /etc/skel/.codex/config.toml "Codex: the local model provider"
	has /etc/skel/.codex/local.config.toml "Codex: profile local"
	has /etc/skel/.config/opencode/opencode.json "opencode: the local model provider"
	# pstack (decision 0011): installed, but nothing of it fires unless the person types /potato.
	has /usr/local/share/pstack/skills/poteto-mode/SKILL.md "pstack (for /potato)"
	has /etc/skel/.claude/skills/potato/SKILL.md "the /potato skill"
	if grep -qE '^/usr/local/share/pstack/(skills/setup-pstack|\.claude-plugin|plugin\.json)' "$tmp/files"; then
		bad "pstack's setup-pstack or plugin manifest is in the image"
	else
		ok "pstack without setup-pstack and without a plugin manifest"
	fi
	if grep -qE '^/etc/skel/(\.claude/(rules|agents|hooks|plugins|settings[^/]*\.json)|\.agents|\.gemini/skills|\.codex/skills)(/|$)' "$tmp/files"; then
		bad "rules, agents, hooks, plugins or settings under /etc/skel that agents load on their own"
	else
		ok "no rules, agents, hooks or plugins that load on their own"
	fi
	potato=$(unsquashfs -cat "$tmp/filesystem.squashfs" etc/skel/.claude/skills/potato/SKILL.md 2>/dev/null || true)
	if grep -qx 'disable-model-invocation: true' <<<"$potato"; then
		ok "/potato runs only when typed"
	else
		bad "/potato can be started by the model on its own"
	fi
	if grep -q '"potato": "deny"' <<<"$(unsquashfs -cat "$tmp/filesystem.squashfs" etc/skel/.config/opencode/opencode.json 2>/dev/null || true)"; then
		ok "opencode does not offer /potato"
	else
		bad "opencode can load /potato from ~/.claude/skills"
	fi
	if grep -qiE '\.gguf$' "$tmp/files"; then
		bad "a model file in the image: models belong on PA-DATA ($(grep -iE '\.gguf$' "$tmp/files" | head -n 3 | tr '\n' ' '))"
	else
		ok "no model files in the image"
	fi
	if grep -qiE '/(libcuda|libcudart|libcublas)[^/]*\.so|/nvidia(-drm|-modeset|-uvm|-peermem)?\.ko' "$tmp/files"; then
		bad "CUDA or NVIDIA's own kernel module in the image (decision 0008: Vulkan only)"
	else
		ok "no CUDA and no NVIDIA kernel module"
	fi
	has /usr/local/bin/pa-installers "installers menu (pa-installers)"
	has /usr/bin/wimlib-imagex "wimlib, to split install.wim for a slot (wimtools)"
	has /etc/systemd/system/multi-user.target.wants/pocketagent-vault-save.path "reports and refreshed sign-ins saved to the vault as they change"
	has /etc/systemd/system/pocketagent-vault-save.service "the service that saves them"
	has /etc/systemd/system/multi-user.target.wants/pocketagent-vault-shutdown.service "the vault saved and locked at shutdown"
	while IFS='|' read -r cmd _ label; do
		has "/usr/local/bin/$cmd" "$label"
	done < <(grep -v -e '^[[:space:]]*#' -e '^[[:space:]]*$' "$ROOT/live/config/includes.chroot/etc/pocketagent/agents.list")
	# VPN (decision 0005): pa-vpn, WireGuard and Tailscale are there; tailscaled is off at boot.
	has /usr/local/bin/pa-vpn "VPN menu (pa-vpn)"
	has /usr/bin/wg "WireGuard tools"
	has /usr/bin/tailscale "Tailscale"
	if grep -qE '^/etc/systemd/system/[^/]+\.wants/tailscaled\.service$' "$tmp/files"; then
		bad "tailscaled starts at boot"
	else
		ok "tailscaled does not start at boot"
	fi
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

# 3a. Entries for a machine that does not reach the menu: messages on screen, basic graphics.
if grep -q 'systemd.show_status=1' "$tmp/grub.cfg" && grep -q 'nomodeset' "$tmp/grub.cfg" &&
	grep -q 'systemd.show_status=1' "$tmp/live.cfg" && grep -q 'nomodeset' "$tmp/live.cfg"; then
	ok "boot menus have \"show boot messages\" and \"basic graphics\""
else
	bad "boot menus lack \"show boot messages\" or \"basic graphics\""
fi

# 3b. Installer entries (decision 0007): grub starts a filled slot with its own boot loader.
if grep -q 'pa_start PA-WINDOWS' "$tmp/grub.cfg" && grep -q 'pa_start PA-LINUX1' "$tmp/grub.cfg" &&
	grep -q 'chainloader' "$tmp/grub.cfg" && grep -q 'pocketagent.env' "$tmp/grub.cfg"; then
	ok "UEFI boot menu offers the installers in the stick's slots"
else
	bad "UEFI boot menu (boot/grub/grub.cfg) has no installer entries"
fi

# 3c. No installers in the public image: they belong on the owner's own stick only.
{
	xorriso -indev "$iso" -find / -type f 2>/dev/null | tr -d "'"
	[ -f "$tmp/files" ] && cat "$tmp/files"
} >"$tmp/all-files"
if grep -iqE '\.(iso|wim|swm|esd)$|/PA-INSTALLER\.txt$|/bootmgr(\.efi)?$' "$tmp/all-files"; then
	bad "installer or Windows files in the image: $(grep -iE '\.(iso|wim|swm|esd)$|/PA-INSTALLER\.txt$|/bootmgr(\.efi)?$' "$tmp/all-files" | head -5 | tr '\n' ' ')"
else
	ok "no installers or Windows files in the image"
fi

# 4. The POCKETAGENT partition (decision 0002): FAT32 after the ISO, with pocketagent-setup
#    for every system, and no vault: the image is the same for everyone.
part=$(bash "$ROOT/scripts/mbr-partitions.sh" "$iso" | awk '$2 == "0x0c" { print $3; exit }')
if [ -n "$part" ]; then
	img="$iso@@$((part * 512))"
	if grep -q 'POCKETAGENT' <<<"$(mlabel -i "$img" -s :: 2>/dev/null)"; then
		ok "POCKETAGENT partition (FAT32, label POCKETAGENT)"
	else
		bad "the appended FAT32 partition is not labelled POCKETAGENT"
	fi
	mdir -b -i "$img" ::/ >"$tmp/part-root" 2>/dev/null || true
	mdir -b -i "$img" ::/setup >"$tmp/part-setup" 2>/dev/null || true
	mdir -b -i "$img" ::/debloat >"$tmp/part-debloat" 2>/dev/null || true
	for f in POCKETAGENT.txt AGENTS.md CLAUDE.md GEMINI.md; do
		if grep -q "/$f\$" "$tmp/part-root"; then ok "$f on the partition"; else bad "no $f on the partition"; fi
	done
	skill=.claude/skills/pocketagent-setup/SKILL.md
	if grep -q '^name: pocketagent-setup$' <<<"$(mtype -i "$img" "::/$skill" 2>/dev/null)"; then
		ok "setup skill ($skill) on the partition"
	else
		bad "no setup skill ($skill) on the partition"
	fi
	for f in pocketagent-setup-windows-amd64.exe pocketagent-setup-macos-arm64 pocketagent-setup-macos-amd64 pocketagent-setup-linux-amd64; do
		if grep -q "/$f\$" "$tmp/part-setup"; then ok "setup/$f on the partition"; else bad "setup/$f missing on the partition"; fi
	done
	for f in pocketagent-debloat.ps1 Start-Debloat.cmd README.txt; do
		if grep -qi "/$f\$" "$tmp/part-debloat"; then ok "debloat/$f on the partition"; else bad "debloat/$f missing on the partition"; fi
	done
	if grep -qiE '/(vault|reports)$' "$tmp/part-root"; then bad "the image holds a vault or reports"; else ok "no vault and no reports in the image"; fi
else
	bad "no POCKETAGENT partition (MBR type 0x0c) after the ISO"
fi

# 5. Room for the stick layout (decision 0003): POCKETAGENT in MBR slot 3, slot 4 free for
#    the extended partition, and the whole image inside the first 8 GiB.
table=$(bash "$ROOT/scripts/mbr-partitions.sh" "$iso")
if awk '$1 == 3 && $2 == "0x0c" { found = 1 } END { exit !found }' <<<"$table"; then
	ok "POCKETAGENT is in MBR slot 3"
else
	bad "POCKETAGENT is not in MBR slot 3: $(tr '\n' ';' <<<"$table")"
fi
if awk '$1 == 4 { used = 1 } END { exit used }' <<<"$table"; then
	ok "MBR slot 4 is free for the stick layout"
else
	bad "MBR slot 4 is used, the stick layout needs it"
fi
# pocketagent-setup puts slot 1 back after Windows' diskpart drops it (UnshuffleSlots in
# setup/layout.go), assuming this shape: active, type 0x00, from sector 64 up to POCKETAGENT.
slot1=$(od -An -tu1 -j446 -N16 "$iso" | tr -s ' \n' ' ' | awk '{
	printf "%d %d %d %d", $1, $5, $9 + 256 * ($10 + 256 * ($11 + 256 * $12)), $13 + 256 * ($14 + 256 * ($15 + 256 * $16)) }')
pa_start=$(awk '$1 == 3 { print $3 }' <<<"$table")
if [ "$slot1" = "128 0 64 $((pa_start - 64))" ]; then
	ok "MBR slot 1 is the ISO from sector 64 up to POCKETAGENT, as pocketagent-setup restores it"
else
	bad "MBR slot 1 is not what pocketagent-setup restores after diskpart: boot, type, start, size = $slot1; POCKETAGENT at $pa_start"
fi
end=$(awk '{ e = $3 + $4; if (e > m) m = e } END { print m + 0 }' <<<"$table")
if [ "$end" -le $((8 * 1024 * 1024 * 2)) ]; then
	ok "the image ends at $((end / 2048)) MiB, inside the first 8 GiB"
else
	bad "the image ends at $((end / 2048)) MiB, beyond the 8 GiB the stick layout leaves it"
fi

if [ "$failed" -ne 0 ]; then
	echo "check-iso.sh: some checks failed" >&2
	exit 1
fi
echo "check-iso.sh: all checks passed"
