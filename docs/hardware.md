# Hardware tests

pocketagent on real machines: does the image boot with Secure Boot on, without changing a
firmware setting, and does the hardware work? The first entry is MVP work package 2.

## Before you boot a Windows machine

- **BitLocker or Device encryption on?** Make sure you can get the recovery key; for a
  Microsoft account it is at <https://account.microsoft.com/devices/recoverykey>. Booting the
  stick through the one-time boot menu changes nothing Windows measures, but changing a
  firmware setting (Secure Boot, boot order) can make Windows ask for the key at its next
  start.
- **Use Restart, not Shut down**, and press the boot-menu key as the screen goes dark: with
  Fast Startup on, a shutdown is a hibernation and some machines then skip the boot menu.
- Change no firmware setting. If the stick only boots after a change, that is a finding:
  write down which one.

## Checklist

Write the image with [`scripts/write-stick.ps1`](../scripts/write-stick.ps1) (Windows) or
`dd` (Linux), then:

1. **Boot menu**: the stick is listed. Pick its UEFI entry. The key differs per brand:
   Samsung F10, Lenovo F12 (or Fn+F12), Dell F12, HP F9, ASUS F8 or Esc. On Windows, Settings
   → System → Recovery → Advanced startup → "Use a device" works without the key.
   The stick's own boot menu then says pocketagent and starts it after 5 seconds.
2. **Secure Boot**: the pocketagent menu says Secure Boot is on. In a shell (Alt+F2):
   `mokutil --sb-state`.
3. **Start menu** appears on its own after boot. Note how long it took from the boot menu.
4. **Network**: a cable connects on its own; for Wi-Fi pick Network in the menu. Then
   `ping -c 3 deb.debian.org`.
5. **Disk guard**: `pa-diskguard status` shows every internal disk read-only and the stick
   not; `cat /sys/block/nvme0n1/ro` prints `1`. Do not try a real write on your own
   machine: the CI boot test does that on a spare disk.
6. **An agent starts**: pick Claude Code; it shows its sign-in. Finishing the sign-in is
   optional for this test.
7. **Build**: `pocketagent status` prints the image version and agent versions. A photo of
   the screen is enough.
8. **The machine**, for the table below:
   `cat /sys/class/dmi/id/{sys_vendor,product_name,bios_version}` and `lspci -nn | grep -i net`.
9. Anything odd: error messages during boot, a black screen, no keyboard, slow menu.

A Windows partition with BitLocker shows up encrypted on the stick. That is expected; do not
type the recovery key on the stick for this test.

## The local model

With a stick that has `PA-DATA` (decision 0003), Secure Boot on:

1. **The card**: menu → "Local model". The first line names the graphics card and its
   memory. No card, or the wrong memory? `pa-model gpus` and `vulkaninfo --summary` in a
   shell; with NVIDIA also `sudo dmesg | grep -i -e nouveau -e gsp`.
2. **The advice**: which models say fits, tight, partly. Does that match the card?
3. **Load**: pick one that fits (download it on the stick, or at home with
   `pocketagent-setup models get ID`). Note how long loading takes, and from
   `pa-model status` how many layers went to the GPU.
4. **Offline**: unplug the network, start "opencode, with the local model", ask a small
   question. Then the same with Codex.
5. **Speed**: after an answer, the agent's status bar and the menu's "Local model" pane show
   its tokens per second; `pa-model status` adds the prompt's. The raw lines:
   `sudo journalctl -u pocketagent-llama | grep 'tokens per second' | tail -n 2`.
6. **Stop**: "Local model" → stop. The menu's status says off.

## Testing from another computer over SSH

Typing the checks on the test machine is slow. Let yourself in over SSH instead, once the
network is up:

1. In the menu on the stick, pick **Remote help over SSH**.
2. Type your GitHub user name. The menu shows how many keys GitHub has for you and their
   fingerprints; compare them with `ssh-keygen -lf ~/.ssh/id_ed25519.pub` on your own
   computer. Say yes.
3. The menu shows the machine's addresses and its host key fingerprints. From your own
   computer: `ssh agent@ADDRESS`. At the first login, check that the key ssh shows is on
   that list.

The menu locks the live user's password first (live-config sets a default one), and the SSH
server takes keys only, for the user `agent` only. To end the session, pick the item again
and stop it: that removes your keys and ends open sessions. A reboot ends it too.

If you cannot reach the address, check that no VPN on your computer routes the same
network range elsewhere (Tailscale with a subnet route for `192.168.1.0/24`, for example).

## Debloat an installed Windows

For `debloat/pocketagent-debloat.ps1` ([decision 0004](decisions/0004-debloat-inside-windows.md)).
First in a Windows 11 VM (Hyper-V or VirtualBox, a fresh install from Microsoft's ISO), then
on a real PC. Take a VM checkpoint first, so you can run it again from scratch.

1. In Windows, open the `POCKETAGENT` drive, folder `debloat`, double-click
   `Start-Debloat.cmd`. UAC asks; say yes. (In a VM without the stick: copy the folder.)
2. The list shows only what is still to do. `i 1` shows what item 1 changes. Switch a few
   items, type `go`, check the plan, type `yes`.
3. A restore point is made: `rstrui.exe` lists "pocketagent debloat".
4. Every item ends as `ok`. Sign out and in: Start shows no recommendations, the removed
   apps are gone from Start, Widgets is gone from the taskbar.
5. Run it again: "Nothing to do" for what you applied; only what you left off is offered.
6. The Store still opens and installs an app; `winget --version` works.
7. `C:\ProgramData\pocketagent\debloat` has a `.log` and a `.json`.
8. Restore the restore point: the registry items come back, removed apps do not (expected).

Note the Windows edition and version (`winver`) in the table below.

## The hardware workshop

On a machine where the stick boots (package F, `pa-workshop`). Each step writes a report
to `~/work/reports/`; keep them with the results.

1. **Health check**: `sudo pa-workshop health` with the network up. Is every disk listed
   (not the stick), are there temperatures, and does "Firmware updates" show an answer from
   fwupd? On a Windows machine: is "Windows event log" read? Then `--offline` once.
2. **Specs**: `sudo pa-workshop specs`. Do the PCIe and memory tables match the machine?
   Then write the spec sheet's values to a file and run `--expect FILE`.
3. **CPU**: `sudo pa-workshop stress cpu --minutes 5`. Does it find the CPU's sensor? Does
   Ctrl+C stop it and still write a report?
4. **Memory**: `sudo pa-workshop stress memory --minutes 10`.
5. **Graphics card**: `sudo pa-workshop stress gpu --minutes 3`, from the menu's shell on the
   first console. Does the screen show the test and come back after it? On a machine with
   two GPUs, also `--gpu SLOT` with the slot from `lspci -D`. Untested so far, NVIDIA
   (NVK) most of all.
6. **Disk**: `sudo pa-workshop stress disk /dev/nvme0n1 --surface --minutes 5`. Does it find
   the disk's temperature? Afterwards `pa-diskguard status` still shows it read-only.

## Installers (decision 0007)

With the stick laid out (`pocketagent-setup layout`) and the installers on it
(`pocketagent-setup installers` at home), on each machine with Secure Boot on:

1. pocketagent's boot menu lists "Install: ..." for each slot. Pick each one: Windows Setup,
   Ubuntu's and Debian's installers start; stop each before it changes anything. Omarchy's
   entry says it needs Secure Boot off and does not start.
2. In the running menu, "Installers", "Start an installer": the machine restarts and the
   boot menu has the installer preselected. Restart once more: pocketagent starts as
   normal (the choice was used once).
3. The firmware's boot menu (F11, F12, F8 or Esc): are the `PA-WINDOWS` and `PA-LINUX`
   partitions listed? Do they start?
4. Debian's installer: does it find its packages (the "CD-ROM") on the slot?
5. Windows: `pocketagent-setup installers` prints which CA signs its boot manager. Does
   Setup get past "Where do you want to install Windows?" with the split `install.swm`?
6. Only if you decide to: Secure Boot off, Omarchy's installer starts; Secure Boot back on.

## A fresh Windows from the stick

For `pocketagent-setup windows` ([decision 0009](decisions/0009-fresh-windows-answer-file.md)).
First in a Windows 11 VM, then on a real PC. In a VM without the stick: put
`autounattend.xml` on a small second virtual disk or a virtual floppy (FAT), next to
Microsoft's ISO.

1. At home: `pocketagent-setup windows`. Keep the defaults, type a name, read the plan,
   type `yes`. `autounattend.xml` is on `PA-WINDOWS`; open it in a text editor and read it.
2. Start the Windows installer (firmware boot menu, `PA-WINDOWS`, Secure Boot on).
   Windows Setup asks for the language, key, edition and **disk** as always.
3. After the restarts: no Microsoft account screen, no privacy page; the account from
   step 1 signs in without a password.
4. A PowerShell window "pocketagent: finishing this new Windows" opens on the desktop
   (write down: in front or behind, and whether UAC asked). It shows the list with the
   chosen items ticked. Untick one, type `go`, `yes`. A restore point comes first.
5. It asks for a password; set one. Sign out and in: the password is needed.
6. Start shows no recommendations, the removed apps are gone, the Store opens and installs
   an app, `winget --version` works.
7. Run `C:\Windows\Setup\Scripts\pocketagent\pocketagent-firstlogon.ps1` again: the
   debloat says "Nothing to do" (or offers only the one you unticked), no password question.
8. On a Dutch (or other non-English) Windows: the account is an administrator
   (`net localgroup administrators`).
9. `pocketagent-setup windows remove`: the file is gone; the installer is a plain one.

## Results

| Machine | Firmware | Wi-Fi | Image | Secure Boot boot | Wi-Fi works | Disk guard | Notes |
| --- | --- | --- | --- | --- | --- | --- | --- |
| MSI PRO B860-P desktop (MS-7E41), the owner's "Samsung": Intel Core Ultra 5 250KF Plus, AMD Radeon RX 9060 XT, 32 GB, Kingston SNV3S1000G 1 TB and Crucial CT2000P310SSD8 2 TB NVMe | AMI BIOS 1.A80 (2025-12-23), UEFI. Secure Boot was disabled; the owner turned it on for the test (no other change). Keys already enrolled: MSI's, Microsoft UEFI CA 2011 and 2023 | None; wired: Realtek RTL8126 5GbE | 0.1.0-dev.6, CI run 47548945592 | **Yes** (2026-12-06): the menu says Secure Boot on. Booted from the boot menu (F11), UEFI entry of the stick | No Wi-Fi card. **Ethernet works**: DHCP on its own, online, `ping deb.debian.org` 5 ms | **Works**: both NVMe read-only, the stick not. The menu showed "unknown": sbin missing from PATH, fixed in 967e0a8 | The menu said "Network: offline" right after boot, while the cable worked without any setup: the menu drew its status before NetworkManager had finished. Fixed after dev.6. Boot 41 s: firmware 16 s, GRUB 14.5 s (Debian's menu waits for Enter, no timeout), kernel 5 s, userspace 5.6 s. All four agents installed; Claude Code 2.1.337 starts and reaches its sign-in, a long URL to open on another device (input for the QR sign-in). Harmless log noise: ACPI BIOS errors (firmware bugs); adduser says groups powerdev, scanner, bluetooth, debian-tor do not exist (live-config's default groups); amdgpu "securedisplay ta ucode is not available". Checked over SSH, see above. |
| Same MSI desktop, now with one NVMe (Crucial CT1000P3SSD8 1 TB) and a Samsung curved ultrawide | Same; Secure Boot on | Same | 0.1.0-dev.59 (main 49b5485), laid out with `pocketagent-setup layout` on Windows, vault set up | **Grub menu yes; then a black screen** (2026-12-18) as soon as amdgpu takes over the display; dev.6 showed the menu on this machine. With `nomodeset` added in grub the menu appears: Secure Boot on, network online | Not tested | **Works**: the NVMe read-only, the stick not | **Black screen with amdgpu**: cause not known yet; "save boot messages to the stick" (PR 18) is to capture the kernel log. **Vault, Installers and Local model could not open the stick** ("no POCKETAGENT partition", `Can't open blockdev`, "no PA-DATA partition"): Windows' diskpart had dropped the ISO's MBR entry (slot 1), so live-boot mounted the whole disk. Fixed in PR 16; after `pocketagent-setup layout` put the table right the vault unlocks and Installers reads the stick ("No installer on this stick yet"). Harmless: "Lockdown: stress-ng: debugfs access is restricted" under Secure Boot. |
