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
    etc/pocketagent/tmux.conf      tmux for the agent: the F11 key, the status line
    usr/local/bin/pocketagent      the start menu
    usr/local/bin/pa-qr            the agent's sign-in link as a QR code
    usr/local/sbin/pa-diskguard    the disk guard
    usr/local/sbin/pa-inventory    the machine inventory, a read-only report
    usr/local/bin/pa-remote-help   remote help over SSH
scripts/                    build.sh, check-iso.sh, test-vm.sh, lint.sh, install-build-deps.sh
                            test-pa-qr.sh (run by lint.sh)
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
6. Picking an agent starts it in tmux, in `~/work`, where the rules sit as `AGENTS.md`,
   `CLAUDE.md` and `GEMINI.md`. The agent asks you to sign in; F11 shows its link as a QR
   code for your phone (see "Signing in").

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

## Signing in

The stick has no browser, so you sign in on your phone. The menu starts every agent in
tmux, on its own socket with `/etc/pocketagent/tmux.conf`, and the session ends with the
agent. The status line says **F11: sign-in link as QR**. F11 opens a popup over the whole
screen with `pa-qr`, which:

1. reads the agent's pane (`tmux capture-pane -J -e`), with the lines the terminal wrapped
   joined;
2. takes the last http(s) link: from its hyperlink (OSC 8) if the agent printed one,
   else from the text, joining the parts if the agent cut the link at the right edge
   itself;
3. shows it as a QR code (error correction L) with the link as text below it. If it finds
   no link, or the code does not fit, it says so and shows the link as text.

**Drawing the code on the Linux console.** Claude Code's link is about 430 characters: a
code of 73 by 73 modules. With two coloured spaces per module (`qrencode -t ANSI`, any
font) it needs about 80 rows, and a 1080p screen has 67. Half blocks (▀ ▄) put two rows of
modules in one line, about 40 rows, but the fonts console-setup loads by default do not
have them (the full block █ they do). So `pa-qr` draws the large code when it fits. Else,
on the Linux console, it loads console-setup's KOI8-R font (`CyrKoi-Fixed16`, which has
the half blocks) on that console, with `sudo`, and puts the old font back when you close
the popup. A 500-character link then fits from 1024 x 768 up. Over SSH, the half blocks
are used without a font change.

**Why F11.** The Linux console must deliver it to tmux, and no agent may use it. F12 is
Gemini CLI's debug console; Codex uses F2 to F4 and F7 to F9; opencode uses F2; Claude
Code uses no function keys. tmux has no prefix key here, because all four agents use
Ctrl+B.

### The agents

Checked in each agent's docs and source on 2026-12-06 (Claude Code 2.1.337, Codex 0.174.0,
Gemini CLI 0.72.0, opencode 1.19.6).

| Agent | Sign-in on a console without a browser | Does F11 help? |
| --- | --- | --- |
| Claude Code | Shows a link and waits at "Paste code here if prompted". After you sign in, the page on the phone shows a code. | Yes, for the link. The code is long (with a `#` in the middle) and typed by hand. |
| Codex CLI | `codex login` waits for a redirect to `localhost:1455`, which a phone cannot reach. "Sign in with Device Code" on its sign-in screen, or `codex login --device-auth`, shows a short link and a one-time code to type on the phone. Device code sign-in is in beta; turn it on in ChatGPT's security settings first. Or an API key: `printenv OPENAI_API_KEY \| codex login --with-api-key`. | Yes, with the device code. Nothing to type on the stick. |
| Gemini CLI | Without a display it prints a link and asks "Enter the authorization code" (5 minutes, 2 tries). Or `GEMINI_API_KEY`. | Yes, for the link. The code is typed by hand, as for Claude Code. |
| opencode | `/connect`, or `opencode auth login`, per provider. "ChatGPT Pro/Plus (headless)" and GitHub Copilot use a device code; "ChatGPT Pro/Plus (browser)" redirects to localhost and fails from a phone; Anthropic and OpenCode Zen take an API key. | Yes, for the device-code providers. Not for API keys. |

### Known gap: the code back to the stick

Claude Code and Gemini CLI want a code from the phone typed back on the stick, and
Claude's is long. Today you type it by hand. Two ways out:

1. **A one-time page on the local network.** A second QR code opens
   `http://ADDRESS:PORT/TOKEN` on the phone, with a random token and one input field. The
   stick accepts a single line of a strict character set (for Claude: letters, digits,
   `-`, `_` and `#`), types it into the agent's pane with `tmux send-keys -l`, and closes
   the port. Small (python3 is on the stick), but the phone must be on the same network
   (not on mobile data or a guest Wi-Fi that isolates clients), and a port is open for a
   minute. A code caught on the way is of little use: the sign-in also needs a secret
   (PKCE) that never leaves the stick.
2. **No sign-in on the stick at all.** With the vault (MVP work package 6) you sign in once
   on your own computer, for Claude Code with `claude setup-token`. The QR key stays as the
   fallback, with the code typed by hand.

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

## Hardware workshop

`sudo pa-workshop` (`/usr/local/sbin/pa-workshop`, with its logic in
`/usr/local/lib/pocketagent/workshop.py`) judges the hardware. It needs no agent, and each
command writes a Markdown report to `~/work/reports/`, owned by the user `agent`.

| Command | Report | What it does |
| --- | --- | --- |
| `health [--offline]` | `YYYY-MM-DD-health.md` | a verdict per part: good, watch or replace, with the reason |
| `specs [--expect FILE]` | `YYYY-MM-DD-specs.md` | PCIe and SATA links, memory layout, and the machine next to its spec sheet |
| `stress cpu` | `YYYY-MM-DD-HHMM-stress-cpu.md` | `stress-ng --cpu 0 --cpu-method all --verify`, 10 min |
| `stress memory` | `...-stress-memory.md` | `memtester` on 85% of the free memory less 512 MB, 30 min |
| `stress gpu` | `...-stress-gpu.md` | `vkmark` on the console through KMS (Vulkan, Mesa), 10 min |
| `stress disk DISK [--surface]` | `...-stress-disk-NAME.md` | `fio --readonly` read speed; `--surface` reads every block with `badblocks`, 60 min |

Stress reports carry the time, so a test before and after cleaning a fan can be compared.

**Health check.** The parts and where their verdict comes from:

- Disks: SMART and the NVMe health log (`smartctl --json -a`, 20 s per disk, never the
  stick), and disk I/O errors in the kernel log. Replace: SMART failed, pending or
  uncorrectable sectors, 100 or more reallocated sectors, an NVMe critical warning for
  spare, reliability or read-only, endurance used up, or no answer in time. Watch: a few
  reallocated sectors, media errors, CRC errors (the cable), entries in the disk's own
  error log, 80% of the endurance used, hot at rest.
- Memory: ECC errors from EDAC (`/sys/devices/system/edac`) and machine checks in the
  kernel log. Without ECC there is nothing to read: the verdict says so and points at the
  memory stress test.
- Cooling: every hwmon temperature at rest, against its own limit, and the CPU against
  65 C (watch) and 80 C (replace: the cooler does not work). Fans are listed, not judged.
- Battery: watch from 20% wear, replace from 40%.
- Firmware: `fwupdmgr refresh` and `fwupdmgr get-updates --json` list updates from LVFS.
  Nothing is installed; `fwupd-refresh.timer` is off. Needs the network; `--offline` skips it.
- Kernel log since boot: memory, PCIe, disk, graphics and overheating errors.
- Windows' System event log, last 30 days: disk, NTFS, storage controller resets, WHEA
  hardware errors, unexpected shutdowns, blue screens and graphics driver resets, read
  with python3-evtx. Only from an NTFS partition that the disk guard keeps read-only,
  mounted with `mount -t ntfs3 -o ro` under `/run/pocketagent/` and unmounted after; the
  stick, BitLocker volumes and disks that did not answer SMART are skipped.

**Stress tests.** Each runs under a watchdog in `workshop.py` that samples the temperature
once a second and stops the load (SIGTERM to its process group, then SIGKILL) at the time
limit, at the temperature limit, or on Ctrl+C. The report says which. Defaults: CPU,
memory and graphics card 90 C; disks 60 C for a hard disk and 75 C otherwise; change
them with `--max-temp`, the time with `--minutes`. Without a temperature sensor for the
part the test does not start, unless `--allow-no-sensor` is given. The CPU test also logs
the clock speed and Intel's thermal throttle counters; the graphics test reads the kernel
log for GPU hangs and the PCIe link under load.

**Disks stay read-only.** `fio` always runs with `--readonly`, which opens the disk
read-only; `badblocks` runs in its default read-only mode, never `-w` or `-n`. The surface
scan reads in pieces of 1 GiB, so the limits work, and a piece that takes more than five
minutes means the disk stalls: the test stops. A disk SMART already judges "replace" is not
tested at all, because a long read can finish it off; copy its data off first. The stick
cannot be tested. `scripts/test-workshop.py` checks these rules in the source.

**Spec comparison.** Without a spec sheet it reports what needs none: a PCIe device on
fewer lanes or a lower generation than both it and its slot can do (a graphics card slows
its link at rest, so for those only the width counts), a SATA disk below its top link
speed, one memory module where there are more slots (single channel), modules of
different sizes, and memory Linux cannot see. With `--expect FILE`, a file of
`key: value` lines from the maker's spec sheet (cpu, memory_gb, memory_type, memory_speed,
memory_modules, gpu, wifi, disk; the report shows a template), every line is compared. An
agent can look the sheet up and write that file; the tool itself needs no network.

**Split.** The bash part collects what needs root and a time limit (the same `run` as
`pa-inventory`); the Python part reads that and `/sys`, judges, and runs the stress
tests. The Python part takes `PA_SYS` and `PA_PROC`, so `scripts/test-workshop.py` (run by
`scripts/lint.sh`) tests every verdict against a fake `/sys` without hardware.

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
