# MVP plan

The smallest pocketagent worth handing to someone else, and the order to build it in.

## The goal in one sentence

Set the stick up once on your own computer. Then plug it into a PC you don't own, with
Secure Boot on, type your passphrase, and within two minutes have an agent signed in and
diagnosing the machine read-only, with the report kept encrypted on the stick.

## The acceptance test

The MVP is done when this runs end to end on **two different machines**, one of them a
Windows 11 laptop with Secure Boot on, without changing a firmware setting:

1. Write the release ISO to a stick: `scripts/write-stick.ps1` or Rufus in DD mode on
   Windows, `dd` on Linux.
2. **On your own computer**, with the stick plugged in: run `pocketagent-setup` from the
   stick's `POCKETAGENT` drive. Choose a passphrase and sign Claude Code in with your
   normal browser. Once.
3. **On the target machine**: boot from the stick through the boot menu (F12, F9, Esc, ...).
   Type the passphrase in the pocketagent menu.
4. Connect to Wi-Fi. Pick Claude Code: it is signed in already.
5. Ask: "Diagnose this machine." The agent lists the disks, reads SMART, mounts the Windows
   partition read-only, and explains what it found.
6. The disks stay read-only throughout: a deliberate write fails at the disk guard.
7. The report is saved encrypted on the stick. Back on your own computer,
   `pocketagent-setup` opens it.

And a second scenario, **fix it**: a second-hand Windows PC set up in a language you don't
read (the real case: a PC from Marktplaats in Hungarian).

1. Boot the stick, sign in, ask the agent what is wrong.
2. Where Windows can be repaired in place, the agent proposes the fix; you allow the disk
   (`sudo pa-diskguard allow`) and it carries the fix out.
3. Where a clean start is better (a single-language edition, a previous owner's account),
   reboot into the Windows installer on the same stick and install Windows in Dutch. The
   installer wipes the previous owner's data, and Windows activates again with the
   machine's own licence.

And CI is green: lint, build, the ISO check, and a VM boot test with Secure Boot on.

## In scope

| # | Work package | Size | What "done" means |
| --- | --- | --- | --- |
| 1 | **Green build** | S–M | CI builds the ISO and `check-iso.sh` passes. Fix whatever the first runs turn up (package names, shellcheck, live-build details). ISO under 2 GiB, the GitHub release asset limit. |
| 2 | **First boot on real hardware** | S | The CI artifact boots on the owner's test machine with Secure Boot on: menu appears, the network works, disk guard shows the NVMe as read-only, `pocketagent status` says Secure Boot on. Done early because it tests the riskiest assumption. **Done 2026-12-06** on an MSI desktop with a cable; Wi-Fi waits for a laptop (package 9). Checklist and results: [hardware.md](hardware.md). |
| 3 | **Boot test in CI** | M | QEMU with OVMF, Secure Boot on, Microsoft keys enrolled, the ISO as a USB stick and a spare disk. On the serial console: the kernel reports Secure Boot enabled, the disk guard marks the spare disk read-only, a write to it fails, and the menu service starts. Needs a serial console in the kernel command line and a grub timeout. |
| 4 | **Sign in from the phone** | S | The fallback when there is no vault on the stick. Agents run inside tmux. One key (shown on screen) finds the last link the agent printed and shows it as a QR code (`qrencode`). Verified for Claude Code and one other agent. |
| 5 | **Machine inventory** | S | `pa-inventory` writes a report with model, serial, firmware, CPU, RAM, disks with SMART health, battery and network adapters. Read-only, no agent needed. The agent rules make it step 1. |
| 6 | **Encrypted vault, set up on your own computer** | L | The build appends a 256 MiB FAT32 partition `POCKETAGENT` to the image. `pocketagent-setup` (Go, for Windows, macOS and Linux, on that partition) creates a post-quantum age vault with your passphrase and signs agents in with your own browser, by hand or through a setup skill an agent runs; the same tool on the stick sets it up there when it was not done beforehand: `claude setup-token` for Claude Code, API keys or credential files for the others. On the target machine the menu unlocks the vault into RAM, writes refreshed tokens and reports back encrypted, and `pocketagent-setup` reads the reports at home. Design: [decision 0002](decisions/0002-encrypted-vault.md), [encryption research](research-encryption.md). **Part 1 built 2026-12-18**: the partition, `pocketagent-setup` (vault, passphrase, Claude Code token and API keys) and unlock in the menu. **Part 2 built 2026-12-18**: reports encrypted to the stick as they are written and read at home with `pocketagent-setup reports`, agents' sign-in files saved back as they change and at lock and shutdown, the setup skill on the partition. Still open: the check on real hardware. |
| 7 | **Write and repair** | M | Once you allow a disk, the agent works on it without asking for every file it touches; only the destructive commands in the rules still need a yes per step. Tools for Windows offline: NTFS read-write (only when Windows is fully shut down, not hibernated or in Fast Startup), offline registry editing (`hivex`), file recovery. `AGENTS.md` updated to match. |
| 8 | **Windows installer on the stick** | L | `scripts/add-windows.sh` puts a Windows ISO you downloaded from Microsoft yourself (any language) on a FAT32 partition of the stick, splitting `install.wim` to stay under 4 GiB. Boots with Secure Boot on through Microsoft's own boot loader. pocketagent ships no Windows files. |
| 9 | **Second machine** | S | The acceptance test on a second machine, ideally an older desktop or a BIOS-only PC. Results in `docs/hardware.md`. |
| 10 | **Release v0.1.0** | M | A tag builds the ISO, its SHA-256 and the release notes on GitHub Releases. README: how to write the stick on Windows and Linux. A short demo video of the acceptance test. |

## Order

```
1 Green build ─► 2 First real boot ─► 3 CI boot test
                                   ├─► 4 QR sign-in ─► 5 Inventory ─► 6 Encrypted vault ──────┐
                                   └─► 7 Write and repair ─► 8 Windows installer ─────────────┴─► 9 Second machine ─► 10 Release
```

Once the build is green, packages 4, 5, 6 and 7 are independent of each other, so they can
run in parallel. Package 8 shares the stick layout with 6, so it follows it in design.

## Not in the MVP

These come straight after, in this order of priority:

- **Tasks from your own account** (roadmap M3): the most distinctive idea, and too big to
  get right in the first release.
- Auto-lock of the vault, a FIDO2 security key as a second factor, and a bigger
  `POCKETAGENT` partition (see [decision 0002](decisions/0002-encrypted-vault.md)).
- More Windows playbooks (boot repair from the recovery environment, driver problems) (M4).
- Narrowing the agent's root access, pinned Debian snapshots and agent versions.
- Offline model, SSH or LAN sharing, joining your own tailnet at boot, a nicer console (M5).

## Risks

| Risk | What we do |
| --- | --- |
| **Secured-core PCs** (some Lenovo, Dell, Microsoft Surface) ship with the "Microsoft 3rd-party UEFI CA" disabled. Then no Linux shim boots, Debian's included, without a firmware change. | Detect it in the hardware tests, document the one setting to change, and say so in the README. Not solvable from the stick. |
| **ISO over 2 GiB** with all firmware and four agents. | Watch the size from the first green build. Options: xz squashfs, leave out GPU firmware few machines need, or host the ISO outside GitHub Releases. |
| **Agent sign-in on a text console** differs per agent (browser link, device code, paste-back). | MVP promises Claude Code plus one other agent; the rest are best effort and say so in the menu. |
| **Disk guard and device-mapper**: LUKS, LVM or RAID volumes opened on a read-only partition. | Covered by the CI boot test; the rules already say `--readonly`. |
| **Windows or macOS does not mount the `POCKETAGENT` partition** of a hybrid ISO stick, so `pocketagent-setup` cannot be started from it. | Checked in work package 2. Fallbacks: the setup tool from the GitHub release, pointed at the stick; or setup in the live system as a last resort. |
| **Microsoft's 2023 Secure Boot CA**: new machines may trust only the 2023 CA. | Debian's current shim is signed with both; `check-iso.sh` should check for the 2023 signature too. |
