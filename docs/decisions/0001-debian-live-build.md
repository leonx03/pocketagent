# 0001: Debian 13 with live-build as the base

- Status: accepted
- Date: 2026-12-05

## Context

pocketagent has to boot on machines that are not ours. Many of them ship with Secure Boot
on, and the person at the keyboard may not be allowed, or able, to turn it off.

The candidates were SystemRescue, a custom Arch image (archiso), NixOS, a custom Ubuntu
image, and Debian with live-build.

| | Secure Boot as shipped | Reproducible builds | Build tooling |
| --- | --- | --- | --- |
| SystemRescue | no (Arch based) | fair | easy (`sysrescue-customize`) |
| Arch (archiso) | only with own keys | fair | fair |
| NixOS | only with own keys | excellent | steep |
| Ubuntu | yes | fair | no official tool |
| **Debian live-build** | **yes** (Debian's signed shim, grub, kernel) | good (pin with snapshot.debian.org) | documented, used for Debian's own live images |

## Decision

Debian 13 ("trixie") built with live-build, using Debian's signed shim, grub and kernel,
with `--uefi-secure-boot enable` so a build without them fails.

## Consequences

- The image boots with Secure Boot on, on the same terms as Debian's own live images.
- Out-of-tree kernel modules (ZFS, NVIDIA) do not load with Secure Boot on unless a
  machine owner enrols a key (MOK). In-kernel filesystems (ext4, XFS, btrfs, NTFS via
  ntfs3, exFAT, LUKS, LVM) work.
- Microsoft's 2011 Secure Boot CA expired in 2026. Debian's current shim is signed with
  both the old and the new CA; a build must use a current shim-signed package.
- Node.js from Debian 13 (20.x) is too old for some agents; a pinned Node.js LTS from
  nodejs.org with a checksum in the repository goes into the image instead.
- Builds need Linux (or a privileged Debian container). CI builds every push.
- Reproducibility is not automatic: pinning the Debian archive to a snapshot date and the
  agent versions is on the roadmap.
