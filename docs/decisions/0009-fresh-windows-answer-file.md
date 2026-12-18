# 0009: A fresh Windows from the stick comes debloated: the answer file

- Status: proposed
- Date: 2026-12-18

## Context

Roadmap M4 has two debloat routes. [Decision 0004](0004-debloat-inside-windows.md) is the
second: tidy up an installed Windows from inside it. This record is the first (package E1):
a Windows installed from the stick's own installer (`PA-WINDOWS`, [decision
0003](0003-stick-layout.md), filled by package C) should come up debloated, with the
choices made at home and nothing hidden:

- preinstalled apps removed, minimal diagnostic data, no ads in Start;
- a local account, not a Microsoft account;
- the Microsoft Store kept.

Windows Setup reads an answer file, `autounattend.xml`, from the root of a removable drive.
Since Windows 11 24H2/25H2 the OOBE tricks for a local account (`oobe\bypassnro`,
`ms-cxh:localonly`) are gone; an answer file with `LocalAccounts` is the supported way
left, as used for unattended installs in companies.

There is no Windows file in the image or the repository: the installer itself comes from
Microsoft at home (package C). Only the answer file and our own scripts are ours.

## Decision

`pocketagent-setup windows` (at home, Windows, macOS or Linux) shows a short list, all on by
default:

1. remove preinstalled apps;
2. no ads and suggestions;
3. minimal diagnostic data;
4. a local account (the person types its name);
5. show the list and ask "yes" at the first sign-in;
- and, fixed: keep the Microsoft Store.

It shows the plan in plain words, asks "yes", and writes `autounattend.xml` to the root of
`PA-WINDOWS`. `pocketagent-setup windows plan` prints the file without writing it;
`pocketagent-setup windows remove` deletes it (a plain installer again). It never replaces
an answer file it did not write (a marker in the file).

The answer file:

| Pass | What | Why |
| --- | --- | --- |
| windowsPE | **nothing** | Windows Setup asks for the language, edition, product key and **the disk**, as always. Nothing is erased without that screen. No TPM or Secure Boot check is skipped. |
| specialize | one command: write the scripts in `<Extensions>` to `C:\Windows\Setup\Scripts\pocketagent` | the scripts travel inside the answer file (readable there), so nothing else on `PA-WINDOWS` is ours and the stick may be pulled after the first restart |
| oobeSystem | with a local account: `LocalAccounts` (Administrators, empty password), `HideOnlineAccountScreens`, `HideLocalAccountScreen`. With minimal diagnostic data: `ProtectYourPC` 3 (the privacy page answered "off"). `FirstLogonCommands`: open the first sign-in window. | |

At the first sign-in a PowerShell window opens (`pocketagent-firstlogon.ps1`):

1. it shows what was chosen at home;
2. it runs the debloat script of decision 0004 (carried in the answer file, a copy of
   `debloat/pocketagent-debloat.ps1` from the `POCKETAGENT` drive) with `-Only` the
   **default items** of the chosen groups (Apps, Ads, Privacy). The list lives in one place:
   the debloat script's catalogue. With "ask" on, it shows that list with those items
   ticked; the person can untick and must type "yes". A restore point comes first, as in
   0004;
3. for the local account, it asks once for a password (hidden input, typed twice). No
   password is ever in the answer file or on the stick;
4. it logs to `%ProgramData%\pocketagent\firstlogon` and `...\debloat`. Running it again
   is safe: the debloat script offers only what is not done, the password step is asked
   once.

## Alternatives considered

| Alternative | Why not |
| --- | --- |
| Edit `install.wim` offline (remove provisioned apps, load hives) | Changes Microsoft's image, must be redone for every Windows release, and is invisible to the person. |
| `sources\$OEM$\$$\Setup\Scripts` on `PA-WINDOWS` | Puts our files in the `sources` folder package C owns; documented behaviour varies (configuration sets). The answer file carries the scripts instead. |
| Password typed at home, stored in the answer file | A plaintext (or base64) password on a FAT32 drive. The first sign-in asks instead. |
| Apply everything in `SetupComplete.cmd` as SYSTEM, without a window | Hidden, and per-user settings (ads in Start) need the user's own account. |
| Choose the disk in the answer file | Erases a disk without the person seeing Windows Setup's disk screen: against the safety rule. |
| A separate list of items for the fresh install | Two lists drift apart. Groups and their defaults from 0004's catalogue. |

## Consequences

- `pocketagent-setup` gets `windows` (setup/unattend*.go, setup/unattend/); one line in
  `main.go`.
- Filling the Windows slot ([decision 0007](0007-installers.md)) empties it but keeps an
  `autounattend.xml` that carries the marker "Written by pocketagent-setup windows", so the
  order of `installers` and `windows` does not matter and a newer Windows keeps the choices.
  Any other answer file goes with the old installer.
- The answer file carries a copy of the debloat script as it was on the stick when written.
  After a stick update, run `pocketagent-setup windows` again for the newer list.
- An `autounattend.xml` at the root of a removable drive is also read by a Windows Setup
  started from another medium while the stick is plugged in. This one picks no disk and
  needs no key, so the worst case is a local account and a debloat window on that install.
  `windows remove` takes it away.
- Some steps only show on a real install: whether `LocalAccounts` still skips the Microsoft
  account on the current release, whether the group name `Administrators` works on a
  non-English Windows, and whether the first sign-in window opens in front. Tested in a VM
  first (docs/hardware.md).
