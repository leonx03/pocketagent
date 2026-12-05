# Architecture

## The repository

```
live/                       live-build configuration (lb config/build run in a copy of this)
  auto/config               the image's settings: Debian 13, Secure Boot, firmware, boot options
  config/bootloaders/       the boot menu: our entries, a 5-second timeout, the splash
  config/package-lists/     Debian packages on the live system
  config/hooks/normal/      build steps in the chroot: Node.js, the agents, wiring
  config/includes.chroot/   files copied into the live system as they are
    etc/pocketagent/        AGENTS.md (the agent's rules), agents.list (which agents)
    usr/local/bin/pocketagent      the start menu
    usr/local/sbin/pa-diskguard    the disk guard
    usr/local/sbin/pa-inventory    the machine inventory, a read-only report
    usr/local/bin/pa-remote-help   remote help over SSH
scripts/                    build.sh, check-iso.sh, test-vm.sh, lint.sh, install-build-deps.sh
docs/                       research, decisions, this file, the roadmap
```

## Boot flow

1. Firmware loads shim (signed by Microsoft), shim loads grub (signed by Debian),
   grub loads the kernel (signed by Debian). Legacy BIOS boots through syslinux.
   Both show pocketagent's boot menu, which starts the first entry after 5 seconds. Its
   templates in `live/config/bootloaders/` replace live-build's; the fail-safe entry stays.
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

## Remote help

A helper on another computer can log in over SSH: someone who knows the machine or the
repair better than the person at the keyboard, or the owner testing a stick. **Remote help
over SSH** in the menu (`pa-remote-help`) sets it up:

1. The person types the helper's GitHub user name. The menu fetches
   `https://github.com/NAME.keys` and shows how many keys there are and their fingerprints.
2. The person confirms they trust the helper. The menu says plainly that the helper gets
   the same power as the person at the keyboard, sudo included.
3. The menu locks `agent`'s password (live-config sets a default one), writes the keys to
   `~/.ssh/authorized_keys`, makes host keys if there are none (`ssh-keygen -A`) and starts
   `ssh.service`. It shows the machine's IPv4 and IPv6 addresses and the host key
   fingerprints, for `ssh agent@ADDRESS`.

Picking the item again stops it: it removes the keys, stops the server and ends open
sessions (`ssh.service` alone leaves them running). A reboot stops it too. The menu and
`pocketagent status` show whether it is on.

What keeps it narrow:

- openssh-server is on the stick, but not enabled at boot.
- The image has no SSH host keys: the build removes them, so every stick and every boot
  gets its own. live-config's openssh-server component makes new ones at boot, in RAM
  (it also sets `PasswordAuthentication no` in `sshd_config`).
- `/etc/ssh/sshd_config.d/pocketagent.conf`: keys only, no passwords or
  keyboard-interactive, no root login, only the user `agent`. sshd reads it before
  `sshd_config`, so it wins. `pa-remote-help` checks the server's own reading of its
  settings (`sshd -G`) before it starts it.
- Only a person at a terminal can start it, and the agent's rules forbid setting up SSH
  access itself. As with the disk guard, that is a rule, not a wall: the agent has sudo.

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
