# 0006: Hardware workshop tests stay read-only and stop themselves

- Status: proposed
- Date: 2026-12-18

## Context

The hardware workshop (roadmap M6, `pa-workshop`) judges a machine that is usually not
ours: a health check per part, stress tests, and a comparison with the spec sheet. Stress
tests heat a machine up and can push a weak part over the edge, and the usual disk tests
(`badblocks -w`, `fio` write jobs) destroy data. The disk guard keeps the machine's disks
read-only at the block layer, but root can lift it, and the agent has root.

Reading Windows' own event log is the best source for what went wrong before the stick
booted (disk errors, WHEA hardware errors, blue screens), but it means mounting an NTFS
partition, which `pa-inventory` deliberately never does.

## Decision

1. **Disk tests only read.** `fio` always with `--readonly`; `badblocks` only in its
   default read-only mode, never `-w` or `-n`. No SMART self-tests or settings. There is
   no option to write, and `scripts/test-workshop.py` fails when the source gains one.
2. **Every stress test has a time limit and a temperature limit**, enforced by a watchdog
   that samples once a second and stops the load's whole process group. Without a sensor
   for the part, the test does not start unless the person passes `--allow-no-sensor`.
3. **A disk SMART calls failing is not stress tested**: copy the data off first.
4. **Windows' event log is read from a read-only mount**: `mount -t ntfs3 -o ro`, only when
   the disk guard keeps the partition read-only, unmounted right after. BitLocker volumes,
   the stick and disks that did not answer SMART are skipped.
5. **Firmware updates are listed, never installed** (`fwupdmgr get-updates`), and
   fwupd's refresh timer is off.
6. **The logic is Python, the glue bash.** `pa-workshop` (bash) collects what needs root
   and a time limit; `workshop.py` (Python 3, standard library plus python3-evtx) judges
   and runs the watchdog, and is unit tested against a fake `/sys`. `pa-inventory` embeds
   its Python in a heredoc; for a tool this size a separate module is easier to test.

## Consequences

- No write test means a disk with a write problem but readable sectors can pass. The
  verdict comes from SMART and a full read, which is what matters before copying data off.
- memtester only tests memory Linux does not use. A full test needs memtest86+ from the
  boot menu, where it boots with Secure Boot on (roadmap M6).
- The graphics test (vkmark through KMS) needs a display connected to the card it tests,
  and the console; it takes over the screen while it runs.
- A machine without temperature sensors for a part needs `--allow-no-sensor` and a short
  time limit chosen by the person.
