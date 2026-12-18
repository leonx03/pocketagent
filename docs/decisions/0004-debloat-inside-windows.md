# 0004: Debloat an installed Windows from inside Windows

- Status: proposed
- Date: 2026-12-18

## Context

Roadmap M4 has two debloat routes: a fresh Windows that comes debloated (the stick's
installer with an `autounattend.xml`, package E1) and an installed Windows that is tidied up
afterwards (package E2, this record). For the second one there were two ways:

| | Offline, from the stick (Linux) | Online, inside Windows |
| --- | --- | --- |
| Apps | Edit the Appx state database and the provisioned image by hand: undocumented, breaks between builds | `Remove-AppxPackage -AllUsers`, `Remove-AppxProvisionedPackage -Online`: Microsoft's own, supported |
| Registry | `hivex` on the hives; works, but per-user values need every user's `NTUSER.DAT` | The supported registry provider, the running account's HKCU |
| Restore point | Not possible | `Checkpoint-Computer`, System Restore as the person knows it |
| Disk guard | The Windows disk must be made writable: a write to a disk of the machine | No write from the stick at all |
| BitLocker, Fast Startup | Must be unlocked and fully shut down first | Not an issue |

## Decision

A PowerShell script on the stick's `POCKETAGENT` drive, `debloat/pocketagent-debloat.ps1`,
run inside Windows by the person (double-click `Start-Debloat.cmd`). It:

- runs in Windows PowerShell 5.1 (on every Windows 10 and 11), elevated through UAC;
- keeps every possible change in one list in the script (apps, registry values, one
  service), in plain sight, with a default per item;
- checks the PC first and offers only what is still to do, so a second run changes nothing
  (idempotent);
- shows the list, lets the person switch items and show exactly what each changes, shows the
  plan and waits for "yes";
- makes a System Restore point first and stops if that fails;
- never removes the Store, App Installer, Windows Security or the basic apps (a protected
  list, checked by the tests), never touches the account, OneDrive, Edge or files;
- logs every value before and after on the PC itself (`%ProgramData%\pocketagent\debloat`),
  not on the stick.

## Consequences

- The stick never writes to a Windows disk for debloat; the disk guard is not involved.
- The script needs a working Windows. A Windows that does not boot is repair work
  (MVP work package 7), not debloat.
- Per-user settings go to the account that runs the script. A standard user who elevates
  with another account's password gets a warning; the settings then land in that account.
- The restore point does not bring back removed apps; they come back from the Store.
- Windows changes app names and settings between releases. The list needs a check against
  each new release (a `-List` run on a current Windows shows what is still found).
- Some settings only work on some editions (the `CloudContent` consumer-features policy on
  Enterprise and Education). The item says so.
