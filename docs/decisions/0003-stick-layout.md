# 0003: How the free space on the stick is divided

- Status: accepted (2026-12-18, the owner chose the advised option for all four questions)
- Date: 2026-12-18

## Context

The image is about 1.6 GiB, plus the 256 MiB `POCKETAGENT` partition with the vault
([decision 0002](0002-encrypted-vault.md)). Written to a 128 GB stick, about 117 GiB is left
unused. The owner wants that space for:

- **installers** (roadmap M4): Windows 11, Ubuntu LTS, Debian and Omarchy, put on the stick
  at home by `pocketagent-setup installers` and started from the stick (work package C);
- **local models** (roadmap M5): GGUF files of 1 to 30 GB for `llama-server` (work
  package D);
- later, maybe, **persistence** for `~/work` (roadmap M2).

The layout must be created at home, by `pocketagent-setup`, and on the stick, from the menu,
**without touching the vault**. This record fixes the layout; how each installer boots and
how models are chosen are for packages C and D, but the layout has to make both possible.

### What the stick looks like today

The image is an ISO hybrid with an MBR (and, unused by Windows and Linux here, a GPT and an
Apple partition map). CI build of 2026-12-18 (`0.1.0-dev.16`):

| MBR slot | What | Type |
| --- | --- | --- |
| 1 | the ISO 9660 image (live system) | 0x00 |
| 2 | the EFI system partition inside the ISO (shim, grub) | 0xef |
| 3 | `POCKETAGENT`, FAT32, 256 MiB, appended by `build.sh` | 0x0c |
| 4 | free | |

### Constraints

1. **One free MBR slot.** An MBR holds four primary partitions. Converting the stick to GPT
   would risk legacy BIOS boot of the ISO, which the older-BIOS test machine needs.
2. **Firmware reads FAT only.** UEFI firmware is only required to read FAT. A partition the
   firmware boots from (Windows' `bootmgfw.efi`, a Linux installer's shim) must be FAT32,
   so no file over 4 GiB. Windows' `install.wim` is larger and is split into `.swm` files.
3. **Big files.** Models (up to ~30 GB) and installer ISOs (Ubuntu 24.04.5 desktop: 5.8 GB)
   do not fit FAT32. They need exFAT, NTFS or ext4.
4. **Readable at home.** `pocketagent-setup` writes the installers and models on the owner's
   own computer (Windows first). exFAT is read-write on Windows, macOS and Linux without
   extra software; NTFS is read-only on macOS; ext4 is not readable on Windows or macOS.
5. **Secure Boot stays on.** An ISO kept as a plain file can only be started by
   pocketagent's own grub (Debian's, signed). Under Secure Boot that grub only starts
   kernels signed by Debian: a Debian ISO could boot as a file, an Ubuntu ISO cannot
   (Canonical's key is not in Debian's shim). Debian's signed grub also has no exFAT
   driver (Ubuntu's signed grub 2.12, checked 2026-12-18: `fat`, `ntfs`, `ext2`, `iso9660`,
   no `exfat`; Debian's is built from the same module list, to confirm in package C).
   Ventoy-style booting of any ISO needs its own key enrolled (MOK) on every machine, which
   changes someone else's machine: not an option.
6. **The image gets updated.** A new image (rewritten with `write-stick.ps1`, `dd`, or
   later from the menu) replaces sector 0 and everything up to the end of its
   `POCKETAGENT` partition. Whatever lies beyond that must survive and be found again.

## Decision

### The layout

```
0             ~1.9 GiB                8 GiB                                    end of stick
| ISO + ESP | POCKETAGENT | (free) |  extended partition (MBR slot 4)                     |
|  slot 1,2 |   slot 3    |        | PA-WINDOWS | PA-LINUX1 | PA-LINUX2 | PA-LINUX3 | PA-DATA |
|<-------- image zone, 8 GiB ----->|   FAT32    |   FAT32   |   FAT32   |   FAT32   |  exFAT  |
```

- **The image zone, the first 8 GiB**, belongs to the image: slots 1 to 3, as written.
  The layout never writes there, apart from MBR slot 4 in sector 0. The image is held under
  2 GiB (GitHub's release asset limit); 8 GiB leaves room for a bigger image and a bigger
  `POCKETAGENT` partition later.
- **MBR slot 4 is an extended partition** (type 0x0f) from 8 GiB to the end, holding
  logical partitions. UEFI firmware built on EDK2 (most of it) finds logical partitions
  (`PartitionDxe/Mbr.c` follows the extended chain); Windows and Linux do too. Whether real
  firmware boots from a logical partition is the first thing to test (below).
- **Installer slots: FAT32 logical partitions**, `PA-WINDOWS` of 16 GiB and the Linux slots of
  8 GiB, one installer each, extracted
  from its ISO so the firmware boot menu starts it with its own signed boot loader, as if it
  were the only thing on the stick:
  - `PA-WINDOWS`: Windows 11, with `install.wim` split under 4 GiB. Microsoft's
    `bootx64.efi` starts it with Secure Boot on.
  - `PA-LINUX1` to `PA-LINUX3`: Ubuntu, Debian, Omarchy by default. Each boots through its
    own shim (Ubuntu, Debian). One that needs Secure Boot off (Omarchy's ISO, to check in
    package C) says so in the menu, and the person decides; the stick never changes it.
  8 GiB fits today's largest Linux installer (Ubuntu desktop, 5.8 GB) with room for a newer
  release. Windows 11 outgrew 8 GiB (26H2: an 8.9 GB ISO, 8.28 GiB of files), so
  `PA-WINDOWS` is 16 GiB (amended 2026-12-27). The number of Linux slots is an option of
  the tool (0 to 6).
- **`PA-DATA`: exFAT, the rest** (about 71 GiB on a 128 GB stick):
  - `models/NAME.gguf` with `models/NAME.gguf.sha256` (package D);
  - `isos/` the original ISOs as downloaded, with checksum and signature, so a slot can be
    re-checked and rebuilt without a download, and the "download on the machine" route
    has a place to put a newer one (package C);
  - room for persistence later, as an image file (`persistence` on live-boot's terms) or
    by shrinking into a slot of its own: decided when M2 comes.
- **Labels** say what a partition is, so Windows shows readable drive names. Partition
  type 0x0c (FAT32 LBA) for the slots, 0x07 for `PA-DATA` (exFAT's MBR type).
- Smaller sticks get fewer Linux slots (a 32 GB stick: none, since `PA-WINDOWS` is 16 GiB).
  The tool refuses a stick without room for `PA-WINDOWS` and 4 GiB of `PA-DATA`, so
  anything under 32 GB.

### Creating it: `pocketagent-setup layout`

One planner in Go (`setup/layout*.go`, separate from the vault code) computes the layout
from the stick's size and the chosen slots. It is pure and fully tested. It then hands the
plan to the operating system's own tools, which also format:

| Where | How | Rights |
| --- | --- | --- |
| At home, Windows | a `diskpart` script: `create partition extended`, `create partition logical`, `format` | administrator (a UAC prompt) |
| At home, Linux | `sfdisk` (append slot 4 and the logical partitions), `mkfs.fat`, `mkfs.exfat` | root |
| At home, macOS | not supported: `diskutil` cannot make logical partitions. Use the stick's menu. | |
| On the stick | the menu item "Prepare the free space" runs the Linux route on the boot disk | sudo, a person at the terminal |

This is the only step of `pocketagent-setup` that needs administrator rights at home;
decision 0002's "no admin rights" stays true for everything else.

**What keeps the vault safe**, in this order:

1. **Find the stick, not a disk.** The tool starts from the `POCKETAGENT` drive it runs
   from, finds the physical disk under it, and checks that slot 1 is an ISO 9660 image
   labelled `POCKETAGENT`, slot 3 is the FAT32 `POCKETAGENT` partition and slot 4 is empty.
   Anything else, including a fixed (non-removable) disk or the system disk: it stops.
2. **Show and ask.** It shows the disk (model, size), the current table and the new one,
   and asks the person to type the disk's name, like `pa-diskguard allow`. No terminal, no
   change: an agent cannot run it.
3. **Write only beyond 8 GiB**, plus the 16 bytes of slot 4 in sector 0.
4. **Check after.** Slots 1 to 3 byte for byte as before, and the vault files' SHA-256
   unchanged. The tool reads `vault/` into memory first (it is small and encrypted), and
   if a check fails it says so and offers to write that copy back.
5. **On the stick**, the disk guard is not involved: the stick's own disk is the one disk
   it leaves writable. The tool refuses any disk that is not the boot disk.

**After an image update** sector 0 is new and slot 4 is gone, but the extended partition
and everything in it are untouched at 8 GiB. `pocketagent-setup layout` (and the menu)
detects the extended boot record at 8 GiB and offers to put slot 4 back, without
formatting anything.

**A layout from before `PA-WINDOWS` grew to 16 GiB** (every slot 8 GiB): `pocketagent-setup
layout` sees the small `PA-WINDOWS`, shows the new layout and offers to make it again
(`layout redo` does so for any layout). That erases everything after the image zone: the
slots and `PA-DATA`, with its `isos/`. The person types the disk's name as for a first
layout, and the same checks run after: slots 1 to 3 byte for byte, the vault unchanged.
On Windows the tool first empties MBR slot 4 (only sector 0 is written) so Windows lets go
of the old volumes, then runs the same `diskpart` script as for a new stick; on Linux the
kernel forgets the old partitions (`partx --delete`; a mounted slot stops it) before the
new extended boot records are written. `pocketagent-setup installers` refuses an ISO that
does not fit its slot before anything is copied, and says to run `layout` again.

## Alternatives considered

| Alternative | Why not |
| --- | --- |
| **Convert the stick to GPT** (128 slots) | The ISO hybrid boots legacy BIOS through the MBR; a protective MBR breaks that on older machines, and every image update would have to convert again. |
| **One big exFAT partition in slot 4, installers as ISO files** | Under Secure Boot only Debian-signed kernels start from pocketagent's grub, and that grub cannot read exFAT. Windows and Ubuntu would not start. |
| **One big NTFS partition, Windows chainloaded from pocketagent's grub** | grub reads NTFS and can start Microsoft's boot loader, but the menu would depend on pocketagent's grub for every installer, macOS cannot write NTFS at home, and Ubuntu still would not start. |
| **Grow the `POCKETAGENT` partition** | Resizes the vault's own file system; FAT32 cannot hold models; and an image update would cut it off. |
| **Ventoy, or a signed UEFI:NTFS helper** | Ventoy needs its key enrolled on each machine (MOK): changes someone else's machine. UEFI:NTFS is a third-party boot loader in the chain for little gain over FAT32 slots. |
| **Primary partitions only** (one installer in slot 4) | Room for Windows or one Linux installer, not four. |

## Consequences

- The stick has up to 9 partitions. Windows shows each FAT32 and exFAT partition as a
  drive; that is the point for `PA-DATA` and harmless for the slots.
- Each installer costs a fixed slot (16 GiB for Windows, 8 GiB for Linux), even when its ISO is smaller (Debian netinst:
  under 1 GiB). Simpler than resizing; the tool can make smaller slots later.
- A new `pocketagent-setup layout` command, `setup/layout*.go`, with tests; a menu item on
  the stick; `check-iso.sh` checks that slot 4 is free in the image and the image stays
  inside the image zone.
- `docs/architecture.md`, "The stick", becomes the table of this record.
- Package C fills the slots and `isos/`; package D fills `models/`.

## To verify on real hardware

Before package C builds on it, on the owner's test PC and later on the laptop and the older
BIOS PC:

1. Windows shows `POCKETAGENT`, `PA-WINDOWS`, the Linux slots and `PA-DATA` as drives.
2. The firmware boot menu lists the logical FAT32 partitions (a test file
   `EFI/BOOT/BOOTX64.EFI` is enough: pocketagent's own shim, copied into a slot).
3. pocketagent itself still boots, UEFI and legacy BIOS, and the vault still unlocks.
4. After rewriting the image, the layout is found again and slot 4 is restored.
