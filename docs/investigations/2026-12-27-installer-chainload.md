# Installer entry fails to chainload (2026-12-27)

Status: diagnosed, fix not yet tested. VM scripts: `scripts/windows-vm/`.

On 2026-12-27 the external M.2 ([[pocketagent-usb-sticks]]) booted pocketagent fine on the
Samsung, but the grub entry "Install: Windows 11" failed: `malformed EFI Device Path node has
length=0`, `Application failed, r = 2`, `image not loaded`.

Reproduced in a QEMU VM on the Lenovo: QEMU installed with winget, the M.2 attached read-only
(`\\.\PhysicalDrive1`, snapshot=on, elevated), OVMF code from QEMU plus OVMF_VARS_4M.fd from
Debian's ovmf .deb, because the Windows QEMU build ships no x86 vars. Use a PS/2 keyboard: with
`-device usb-kbd` the monitor's sendkey did not reach grub. There it fails with r = 17.

Cause: grub 2.12 names the whole stick `cd0`, because the hybrid ISO has an El Torito boot
record (sector 17, "EL TORITO SPECIFICATION"). For a partition on a cd-class disk grub finds no
firmware handle, so chainloader gets the whole-disk path
`/USB(0,0)/File(\efi\boot)/File(bootx64.efi)` with no partition node.

Idea being tested when the user stopped: hide El Torito on the stick (change 1 byte at offset
34823, 'E'->'X') so the firmware and grub treat it as a hard disk with MBR partitions. The
ESP is MBR partition 2, type 0xEF. Test it in a qcow2 overlay, never on the M.2 itself
(script idea: qemu-img create -u -b \\.\PhysicalDrive1, qemu-io write). Not yet run.

