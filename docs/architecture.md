# Architecture

## The repository

```
live/                       live-build configuration (lb config/build run in a copy of this)
  auto/config               the image's settings: Debian 13, Secure Boot, firmware, boot options
  config/package-lists/     Debian packages on the live system
  config/hooks/normal/      build steps in the chroot: Node.js, the agents, wiring
  config/includes.chroot/   files copied into the live system as they are
    etc/pocketagent/        AGENTS.md (the agent's rules), agents.list (which agents)
    usr/local/bin/pocketagent      the start menu
    usr/local/sbin/pa-diskguard    the disk guard
    usr/local/sbin/pa-inventory    the machine inventory, a read-only report
scripts/                    build.sh, check-iso.sh, test-vm.sh, lint.sh, install-build-deps.sh
docs/                       research, decisions, this file, the roadmap
```

## Boot flow

1. Firmware loads shim (signed by Microsoft), shim loads grub (signed by Debian),
   grub loads the kernel (signed by Debian). Legacy BIOS boots through syslinux.
2. live-boot mounts the squashfs from the stick and runs the system from RAM.
3. udev and `pocketagent-diskguard.service` set every disk except the stick read-only.
4. live-config creates the user `agent` (sudo, no password) and logs it in on every console.
5. On the first console, `/etc/profile.d/pocketagent.sh` opens the menu: network (nmtui),
   disks, the installed agents, a shell.
6. Picking an agent starts it in `~/work`, where the rules sit as `AGENTS.md`, `CLAUDE.md`
   and `GEMINI.md`. The agent asks you to sign in; you open its link on your phone.

## Agents

`/etc/pocketagent/agents.list` names each agent: `command|npm package|label`. The build
installs each with npm and fails if its command is missing; the menu shows only the agents
that are installed. Versions are the latest at build time and are written to
`/etc/pocketagent/build-info` (`pocketagent status` prints it).

### Rules

Every agent has to see `/etc/pocketagent/AGENTS.md`. Today that works through file names
in `~/work`:

| Agent | Reads |
| --- | --- |
| Claude Code | `CLAUDE.md` |
| Codex CLI | `AGENTS.md` |
| Gemini CLI | `GEMINI.md` |
| opencode | `AGENTS.md` |

A new agent that reads a different file name needs a line in
`live/config/hooks/normal/5020-pocketagent-system.hook.chroot`.

## Safety

The agent runs as a user with root through sudo, because rescue work needs it. What keeps a
mistake from becoming data loss:

1. **The disk guard.** `pa-diskguard` sets every disk and partition of the machine read-only
   at the block layer (`blockdev --setro`), at boot and for every disk plugged in later.
   The stick is skipped. `sudo pa-diskguard allow /dev/DISK` makes one disk writable until
   reboot; it shows the disk's model and serial, asks you to type its name, and refuses to
   run without a terminal, which an agent's tool calls do not have. Every change is logged
   in `/run/pocketagent/diskguard.log` and the journal.
2. **The rules.** `AGENTS.md` sets the order: identify, diagnose read-only, report, ask
   before every write, and stop at a failing disk.

The disk guard is a guardrail, not a sandbox: root can lift it with `blockdev --setrw`.
The rules forbid that. Closing that gap (running the agent without blanket sudo and giving
it a narrow, audited set of root commands) is on the roadmap.

## Machine inventory

`sudo pa-inventory`, or "Machine inventory" in the menu, writes
`~/work/reports/YYYY-MM-DD-inventory.md`, owned by the user `agent`. It needs no agent, and
the rules make it step 1. The report is Markdown: an "Attention" list (failing disks,
BitLocker, a worn battery, a network adapter without a driver), then the machine (model,
serial, firmware, boot mode, Secure Boot, TPM), CPU, memory modules, disks, battery,
network adapters and GPU. Each disk has its model, serial, partitions, disk guard state and
SMART health with the key numbers.

It only reads: `/sys`, `/proc`, `dmidecode`, `lsblk --json`, `smartctl --json -a`, `lspci`,
`mokutil` and `pa-diskguard status`. It mounts nothing and starts no SMART self-test.

- Every command has a time limit (SMART: 20 s per disk). Then it is killed and the report
  says the disk did not answer. A process stuck on a dying disk may not even die from
  SIGKILL, so the script does not wait for it.
- The stick gets no SMART query: a USB bridge that chokes on one could take the running
  system down with it.
- Each part runs on its own. A part that fails leaves a note in the report, and the rest is
  still written.
- The JSON from `lsblk` and `smartctl` is read by a short Python program inside the script;
  the rest is bash and awk.

## Secrets

No keys, tokens or personal data are in the image. Each agent signs in at runtime, the
sign-in lives in RAM and is gone after a reboot.

## The stick (planned)

| Partition | Purpose |
| --- | --- |
| pocketagent | the ISO image, written as is (read-only) |
| POCKETAGENT-DATA (FAT32) | readable from Windows and macOS: settings, Wi-Fi, reports |
| persistence (ext4, optionally LUKS) | `~/work` and sign-ins across boots (live-boot persistence) |
| (optional) installer | a Windows or Linux installer |
