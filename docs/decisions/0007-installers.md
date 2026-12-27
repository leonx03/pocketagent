# 0007: Installers on the stick: where they come from, how they are checked, how they start

- Status: accepted (2026-12-18, the owner chose the advised options: Omarchy stays in the default set, marked "needs Secure Boot off"; Windows in the language he picks on Microsoft's page; Debian netinst by default)
- Date: 2026-12-18

## Context

[Decision 0003](0003-stick-layout.md) gives the stick FAT32 installer slots (`PA-WINDOWS`,
`PA-LINUX1` to `PA-LINUX3`) and an exFAT `PA-DATA` partition with `isos/`. Work package C
fills them with Windows 11, Ubuntu LTS, Debian and Omarchy, with these rules:

- No installer and no Windows file is ever in the public image. Installers go on the
  owner's own stick, downloaded by the owner, at home or on the machine, from the official
  source.
- Every ISO is checked against the project's published checksum, and against its
  signature where the project publishes one.
- Secure Boot stays on. An installer that needs it off says so; the person decides; the
  stick never changes a firmware setting.

### What each project publishes (checked 2026-12-18)

| Installer | Official source | Checksum | Signature | Secure Boot |
| --- | --- | --- | --- | --- |
| Windows 11 | [microsoft.com/software-download/windows11](https://www.microsoft.com/software-download/windows11): the ISO per language, a link valid for 24 hours, behind a browser session | SHA-256 per language, on the same page after the download link is made | none for the ISO (the boot files inside are Authenticode-signed) | yes: Microsoft's own boot manager |
| Ubuntu LTS (26.04.1 today) | [releases.ubuntu.com](https://releases.ubuntu.com/) | `SHA256SUMS` per release | `SHA256SUMS.gpg`, by "Ubuntu CD Image Automatic Signing Key (2012)", `8439 38DF 228D 22F7 B374 2BC0 D94A A3F0 EFE2 1092` | yes: shim signed by Microsoft's UEFI CA |
| Debian stable (13) | [cdimage.debian.org/debian-cd/current](https://cdimage.debian.org/debian-cd/current/amd64/) | `SHA256SUMS` | `SHA256SUMS.sign`, by one of the keys on [debian.org/CD/verify](https://www.debian.org/CD/verify): `1046 0DAD 7616 5AD8 1FBC 0CE9 9880 21A9 64E6 EA7D`, `DF9B 9C49 EAA9 2984 3258 9D76 DA87 E80D 6294 BE9B`, `F41D 3034 2F35 4669 5F65 C669 4246 8F40 09EA 8AC3` | yes: shim signed by Microsoft's UEFI CA |
| Omarchy (4.x) | [omarchy.org](https://omarchy.org); ISO at `iso.omarchy.org/omarchy-VERSION.iso`, VERSION the latest release of [omacom/omarchy](https://github.com/omacom/omarchy/releases) ([omarchy-iso README](https://github.com/omacom-io/omarchy-iso)) | `.sha256` next to the ISO | `.sig` over the ISO, by "Omarchy &lt;pkgs@omarchy.org&gt;", `40DF B630 FF42 BCFF B047 046C F013 4EE6 80CA C571` | **no**: "Turn off Secure Boot" (omarchy-iso README); "does not support Secure Boot by default" ([Framework's guide](https://guides.frame.work/Guide/Omarchy+Linux+Installation+on+the+Framework+Desktop/568)) |

The public keys were fetched from keyserver.ubuntu.com and keys.openpgp.org, compared with
the fingerprints above, and stored minimal (no third-party signatures) in `setup/keys/`.
Public keys are not secrets; the rule "no keys in the repository" is about private keys and
tokens.

**Windows and Microsoft's 2023 certificate.** Microsoft's 2011 Secure Boot certificates
expired in October 2026. New Windows media start from a boot manager signed by "Windows
UEFI CA 2023"; firmware without that certificate in its db refuses it with a Secure Boot
violation ([KB5132953](https://support.microsoft.com/help/5132953)). Microsoft's media keep
the 2011-signed boot manager as a fallback for now.

## Decision

### 1. Getting the ISOs: `pocketagent-setup installers`

One command in pocketagent-setup, the same program at home (Windows, macOS, Linux) and on
the stick. Without arguments, at a terminal, it shows the slots (empty or filled) and a
numbered menu of the default set; each choice runs the routes below. For Ubuntu and Debian
the edition is a numbered choice too. For Windows the menu finds `Win*.iso` in the
Downloads folder (and `PA-DATA/isos/`) and offers each by number, can open Microsoft's
page in the browser with numbered steps for the download and for "Verify your download",
and then asks for the SHA-256 shown there: that stays the trust anchor. When the stick has
no slots yet, the menu offers `layout` (administrator rights; it says how to get them).
Without a terminal it only shows the slots; the subcommands stay for scripts.
(Amended 2026-12-27: the menu replaced a row of yes/no questions that people found hard.)

| Installer | How it gets on the stick |
| --- | --- |
| Ubuntu, Debian, Omarchy | `installers get NAME`: finds the current release at the official source, downloads it into `PA-DATA/isos/` (resumable), checks it, writes the slot |
| Windows 11 | `installers add windows FILE`: the owner downloads the ISO in a browser from Microsoft, in the language they pick, and pastes the SHA-256 the page shows. The tool does not script Microsoft's download page: it is made for browsers, its links expire, and the owner choosing the language there is the point. |
| Anything else, or a newer version | `installers add NAME --url URL --sha256 HASH` (or `--sums URL`): see route 4 below |

**Verification, in order:**

1. Ubuntu and Debian: the checksum file's OpenPGP signature is checked with the embedded
   key *before* anything is downloaded; the ISO's name and checksum come from that signed
   file. The newest LTS series (YY.04, YY even) and the newest point release in it are
   picked from the signed list, so a newer release needs no change to the tool.
2. Omarchy: the `.sha256` gives the checksum; after the download the ISO's own signature is
   checked with the embedded Omarchy key. A bad signature keeps the ISO out of the slots.
3. Windows: the SHA-256 typed or pasted from Microsoft's page.
4. The download is hashed while it streams and only renamed into place when the SHA-256
   matches; a mismatch deletes it.
5. `PA-DATA/isos/` keeps, next to each ISO, its `.sha256`, the signed checksum file and its
   signature, and a `.source.txt` saying where it came from and how it was checked.
   `installers check` checks everything again without the internet.

OpenPGP is done in Go with [ProtonMail/go-crypto](https://github.com/ProtonMail/go-crypto)
(the maintained successor of `x/crypto/openpgp`), so no `gpg` is needed on Windows.

### 2. Writing a slot

The ISO is opened read-only by the operating system (Windows: `Mount-DiskImage`, no
administrator rights; macOS: `hdiutil`; Linux: udisks, or `mount` as root on the stick) and
its files are copied into the slot, so the slot boots exactly as the ISO would.

- Before anything is erased, every file is checked: it must fit FAT32 (under 4 GiB) and the
  slot, and a Linux ISO must have `EFI/BOOT/BOOTX64.EFI`.
- Windows' `sources/install.wim` is split into `install.swm` parts of 3800 MiB: Microsoft's
  DISM on Windows (it asks for administrator rights once, through UAC), wimlib
  (`wimlib-imagex split`) on Linux, macOS and the stick. Windows Setup reads `.swm` parts
  itself.
- A slot is only overwritten after a yes from a person at a terminal, unless it is empty.
  Slots are found by label **on the stick's own disk** only (the disk under the
  `POCKETAGENT` drive the tool runs from).
- The slot's `EFI/BOOT/BOOTX64.EFI` is read after the copy and the Microsoft certificate
  authorities in its signature are recorded. None means it only starts with Secure Boot off:
  that, not the catalog, decides how the slot is marked.
- Last, `PA-INSTALLER.txt` (what it is, where it came from, how it was checked) and
  `pa-installer.cfg` (for grub) are written. A slot without them is never offered.

### 3. Starting an installer with Secure Boot on

Three ways, none of which changes the machine:

1. **pocketagent's boot menu** (UEFI): for each filled slot an entry "Install: TITLE". It
   chainloads the slot's own boot loader. Debian's signed grub hands the image to the
   firmware's `LoadImage`, which checks its signature against the machine's db exactly as
   the firmware's own boot menu would: Microsoft's boot manager for Windows, the
   distribution's Microsoft-signed shim for Ubuntu and Debian.
2. **"Start an installer" in the running menu** (`pa-installers`): writes a one-time choice
   into `boot/pocketagent.env` on the stick's `POCKETAGENT` partition and restarts. grub
   clears the choice with `save_env` before it uses it; if it cannot clear it, it ignores
   it, so the stick can never start an installer twice by itself. No EFI variable
   (`BootNext`) of the machine is written.
3. **The firmware's boot menu**: the slot is a FAT32 partition with `EFI/BOOT/BOOTX64.EFI`,
   so firmware that lists logical partitions shows it (decision 0003, "To verify").

**An installer that needs Secure Boot off** (Omarchy today) gets "(needs Secure Boot off)"
in both menus. With Secure Boot on, grub does not try to start it (it reads `lockdown`) and
says why; the running menu says the same. Switching Secure Boot off is the person's
decision, in the firmware; the stick and the agent's rules never advise it.

**Windows signed with the 2023 CA only**: the running menu compares with the machine's db
(`mokutil --db`) and warns before it restarts.

Legacy BIOS boot of the installers is not offered: Windows 11 needs UEFI, and the slots
carry no BIOS boot code.

### 4. Routes for an installer that is not on the stick

1. **At home**, `pocketagent-setup installers` (above).
2. **On the machine itself**: "Installers" in the stick's menu, "Download an installer",
   runs the same command over the machine's network. It writes only to the stick's own
   partitions; the disk guard is not involved. A newer version comes the same way: the tool
   always asks the official source for the current release.
3. **Found by the agent**: the agent's rules (`/etc/pocketagent/AGENTS.md`, "Installers")
   tell it to find the project's own download, the ISO's https link and the published
   checksum, and to show where each came from. The person runs `pa-installers add NAME
   --url URL --sha256 HASH` and confirms the source by typing its host name. That needs a
   terminal, so an agent's tool call cannot do it. No signature is checked on this route,
   and the record says so.

## Alternatives considered

| Alternative | Why not |
| --- | --- |
| **Script Microsoft's download page** (as Fido does) | Fragile, rate-limited, made for browsers; the owner picking language and edition in the browser is exactly what the brief asks. The checksum check is the same either way. |
| **Write `BootNext` with `efibootmgr`** to start an installer from the running menu | Changes an EFI variable and adds a boot entry on someone else's machine. The one-time choice in grub's environment on the stick changes nothing on the machine. |
| **Ventoy-style: ISOs as files on `PA-DATA`** | Needs its own key enrolled (MOK) on every machine; decision 0003. |
| **`gpg` instead of Go OpenPGP** | Not installed on Windows; a second program to trust and find. |
| **Trust the TLS connection only, no signature** | HTTPS says which server answered, not who built the ISO. Signed checksums are what the projects themselves offer. |

## Consequences

- New: `setup/installers*.go`, `setup/keys/`, `pa-installers` and an "Installers" menu
  item, installer entries in the grub menu, `wimtools` in the image, `scripts/test-installers.sh`
  (run by CI as root), an "Installers" section in the stick's agent rules.
- pocketagent-setup gets one dependency, ProtonMail/go-crypto (and its cloudflare/circl).
- `check-iso.sh` checks that the image holds no ISO, WIM, SWM, ESD or Windows boot manager.
- When a project changes its signing key, the tool refuses its new checksums until
  `setup/keys/` is updated: on purpose.

## To verify on real hardware

On the owner's test PC, then the laptop and the older BIOS PC; results in docs/hardware.md:

1. `pocketagent-setup installers` at home on Windows puts all four on the stick; Windows
   shows the slots' contents.
2. Each of the four starts from pocketagent's boot menu with Secure Boot on (Omarchy: says
   it needs Secure Boot off, and starts after the owner switches it off, if he decides to).
3. The same from "Start an installer" in the running menu (does `save_env` work on FAT32
   under Debian's signed grub?), and from the firmware's boot menu.
4. Debian's installer finds its packages on a FAT32 copy (netinst; it looks for the
   "CD-ROM" on any partition).
5. Windows: Setup accepts the split `install.swm`; which CA the boot manager on the
   downloaded ISO carries, and whether the test PC (which lists the 2023 CA) starts it.
