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
    usr/local/bin/pocketagent      the start menu: what it shows and what each choice does
    usr/local/bin/pa-qr            the agent's sign-in link as a QR code
    usr/local/sbin/pa-diskguard    the disk guard
    usr/local/sbin/pa-inventory    the machine inventory, a read-only report
    usr/local/bin/pa-remote-help   remote help over SSH
    usr/local/bin/pa-vpn           Mullvad and Tailscale, on or off from the menu
    usr/local/bin/pa-vault         the vault on the stick: unlock, lock, set up, save
    usr/local/bin/pa-layout        prepare the stick's free space (decision 0003)
    usr/local/bin/pa-installers    start or download an installer in the stick's slots (decision 0007)
    usr/local/bin/pa-model         the local model: pick, load, stop (decision 0008)
    etc/systemd/system/pocketagent-llama.service   llama-server for the local model
    etc/skel/.codex, .config/opencode              the agents' local-model provider
    etc/systemd/system/pocketagent-vault-*   save reports and sign-ins to the vault
setup/                      pocketagent-setup (Go): the vault, sign-in files, reports, the stick layout,
                            installers in the slots (setup/keys: the projects' public signing keys),
                            local models (models.list is the catalog)
  setup/menu/               pa-menu (Go): draws the start menu on the console (decision 0010)
stick/                      files for the POCKETAGENT partition: POCKETAGENT.txt, the setup skill
debloat/                    the Windows debloat script, also on the POCKETAGENT partition
scripts/                    build.sh, build-setup.sh, check-iso.sh, test-vm.sh, lint.sh,
                            install-build-deps.sh, mbr-partitions.sh, test-pa-qr.sh (run by lint.sh),
                            test-layout.sh (the stick layout on a loop device, as root),
                            test-installers.sh (installers in the slots, same),
                            test-pa-model.sh (run by lint.sh), check-models.sh (the catalog, in CI)
docs/                       research, decisions, this file, the roadmap
```

## Boot flow

1. Firmware loads shim (signed by Microsoft), shim loads grub (signed by Debian),
   grub loads the kernel (signed by Debian). Legacy BIOS boots through syslinux.
   Both show pocketagent's boot menu, which starts the first entry after 5 seconds. Its
   templates in `live/config/bootloaders/` replace live-build's; the fail-safe entry stays.
   For a machine that does not reach the menu there are two more entries: "show boot
   messages" (the kernel's and systemd's messages on screen, for a photo of where it stops)
   , "save boot messages to the stick" (`pa-bootlog` writes them to `logs/` on the
   `POCKETAGENT` drive a minute after boot, for a screen that stays black) and "basic
   graphics" (`nomodeset`: no graphics driver, so no local model).
2. live-boot mounts the squashfs from the stick and runs the system from RAM.
3. udev and `pocketagent-diskguard.service` set every disk except the stick read-only.
4. live-config creates the user `agent` (sudo, no password) and logs it in on every console.
5. On the first console, `/etc/profile.d/pocketagent.sh` opens the menu: a status bar
   (Secure Boot, network, disks, vault), the installed agents and the tools on the left, and
   a pane with the selected item's details and actions on the right. `pa-menu` draws it
   with the console's own colours, so it looks the same with `nomodeset`; without it,
   whiptail shows the same choices as one list (decision 0010). A stick with a locked vault
   opens on "Unlock" (see "The vault").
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
2. **No sign-in on the stick at all.** With the vault (see "The vault") you sign in once
   on your own computer, for Claude Code with `claude setup-token`. The QR key stays as the
   fallback, with the code typed by hand. **Built**; option 1 is not.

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

**Over Tailscale.** On a network that is not yours the helper often cannot reach the
machine's own address (NAT, a guest Wi-Fi). With Tailscale on (VPN, below), remote help
also shows the stick's tailnet address, `ssh agent@100.x.y.z`, for a helper in your
tailnet. Tailscale keeps its shields up, except while remote help is on: then
`pa-remote-help` lowers them (`pa-vpn tailscale shields`), and raises them again when it
stops. Nothing but the SSH server listens: the local model answers on 127.0.0.1 only.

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

## VPN

**VPN** in the menu (`pa-vpn`) turns two VPNs on or off, each on its own. Both are off
at every boot and turned off at shutdown. Design and reasons:
[decision 0005](decisions/0005-vpn.md).

- **Mullvad** hides the machine's IP address. It is plain WireGuard through
  NetworkManager (in Debian's signed kernel), with the stick's own Mullvad key from the
  vault. On: fetch Mullvad's server list, pick an active server in the country (default
  `nl`, `pa-vpn mullvad on de` for another), import the connection from a root-only file
  in RAM, send all DNS to Mullvad, and check with am.i.mullvad.net. Off deletes the
  connection.
- **Tailscale** reaches your own computers. The package comes from Tailscale's repository
  (hook `5040-pocketagent-vpn`); `tailscaled` is off at boot. On: join with the auth key
  from the vault, or show the sign-in link as a QR code. Shields up (nothing in the
  tailnet reaches the stick, except the SSH server while remote help is on) and no
  MagicDNS (use the 100.x addresses it shows). Off logs out, so the stick leaves the
  tailnet at once.

Turning one on needs a person at a terminal, as remote help does. The menu and
`pocketagent status` show what is on. At shutdown, by the menu or any other way
(`pocketagent-vpn-shutdown.service`), both are turned off.

## Secrets

No keys, tokens or personal data are in the image. Your sign-ins live only in the
encrypted vault on your own stick (below); without one, each agent signs in at runtime and
the sign-in is gone after a reboot.

## The vault

Design and reasons: [decision 0002](decisions/0002-encrypted-vault.md).

**The partition.** `build.sh` appends a 256 MiB FAT32 partition labelled `POCKETAGENT`
after the ISO image (`xorriso -boot_image any replay -append_partition N 0x0c`, in the
first free MBR slot). Written to a stick, Windows, macOS and Linux show it as a drive:

```
POCKETAGENT.txt             what this drive is, in plain words (from stick/)
setup/pocketagent-setup-*   the tool for Windows, macOS (arm64, amd64) and Linux
vault/identity.age          after setup: the vault key, encrypted with the passphrase
vault/recipient.txt         its public key, age1pq1... (not secret)
vault/secrets/NAME.age      one file per secret, encrypted to the public key
vault/files/NAME.age        an agent's own sign-in file, encrypted to the public key
reports/NAME.age            a report from a target machine, encrypted to the public key
AGENTS.md, CLAUDE.md, GEMINI.md, .claude/skills/pocketagent-setup/SKILL.md
                            the setup skill, for an agent on your own computer (from stick/)
```

**pocketagent-setup** (`setup/`, Go, built by `scripts/build-setup.sh` and the CI job
`setup`) is the only code that touches the vault, the same program on your computer and on
the stick. The vault key is an age 1.4 post-quantum hybrid identity (ML-KEM-768 + X25519),
encrypted with the passphrase through age's scrypt at work factor 2^19. The passphrase is
six random words from the EFF long list, shown once; `--own` takes your own after a
strength check (five words, 25 characters). Secrets are encrypted to the public key, so
adding one needs no passphrase. Started without arguments (a double click on Windows) it
creates the vault and asks for the Claude Code token; `claude setup-token` runs from it
when Claude Code is installed. Passphrases and tokens go into its own prompt without echo;
without a terminal it refuses (`--stdin` is for tests).

| Secret | Environment variable | Agent |
| --- | --- | --- |
| `claude` | `CLAUDE_CODE_OAUTH_TOKEN` | Claude Code |
| `anthropic` | `ANTHROPIC_API_KEY` | opencode |
| `openai` | `OPENAI_API_KEY` | Codex CLI, opencode |
| `gemini` | `GEMINI_API_KEY` | Gemini CLI |
| `mullvad` | `MULLVAD_WIREGUARD` | none: pa-vpn (`PRIVATEKEY,ADDRESS` from a Mullvad WireGuard config) |
| `tailscale` | `TS_AUTHKEY` | none: pa-vpn (an ephemeral, reusable auth key) |

**On the stick.** `pa-vault` finds the `POCKETAGENT` partition on the boot disk (the disk
guard leaves that disk writable), mounts it at `/run/pocketagent/stick` for the user only,
and runs `pocketagent-setup unlock`, which decrypts every secret into
`/run/pocketagent/secrets` (RAM, 0700, a file 0600 per variable). The menu offers that
once at start, has a "Vault" item (unlock, lock, set up, add), and starts each agent with
only its own variables from that folder (`pa-vault env AGENT`). Lock, and the menu's shut
down, delete the decrypted files.

**Sign-in files.** Besides tokens in environment variables, the vault keeps the
credential file an agent writes and refreshes itself (`setup/files.go`):

| Name | File in the home folder | Agent |
| --- | --- | --- |
| `claude` | `~/.claude/.credentials.json` | Claude Code |
| `codex` | `~/.codex/auth.json` | Codex CLI |
| `gemini`, `gemini-accounts` | `~/.gemini/oauth_creds.json`, `~/.gemini/google_accounts.json` | Gemini CLI |
| `opencode` | `~/.local/share/opencode/auth.json` | opencode |

Unlock (`unlock --home`) puts each stored file in the home folder (RAM, 0600) and writes
a session file in `/run/pocketagent/secrets` with the SHA-256 of each. `sync` writes back
every file that changed since: a refreshed token, or a first sign-in made on the stick.
It only reads regular files of valid JSON up to 1 MiB (a half-written file waits for the
next sync, a link is not followed), and a file that unlock put there and the agent
deleted (it signed out) is removed from the vault too. **Nothing is written back unless
the vault was unlocked in this session**: a sign-in made while it stayed locked, with
someone else's account perhaps, never lands in the vault. Unlock keeps a sign-in file
that is already there and differs from the vault's: it is the newer one.

**Reports.** `reports seal` encrypts every regular file directly in `~/work/reports` to
`reports/NAME.age` on the stick, with the public key only, so it works while the vault
is locked (not without a vault: nothing goes on the stick in plain text). A state file in
`/run/pocketagent/state` holds each report's name on the stick and its SHA-256: an
unchanged report is not written again, a changed one replaces its own copy, and a new
report never replaces one from an earlier boot; it gets the next free name
(`2026-12-18-inventory-2.md`). Reports over 16 MiB, hidden files and links are skipped.
At home, `pocketagent-setup reports` asks the passphrase and decrypts them into a new
private folder, which it opens in Explorer or Finder; `reports list` needs no passphrase.
The guided run offers it when the stick carries reports.

**When it saves.** Saving needs no passphrase, so it happens without asking:

1. `pocketagent-vault-save.path` watches `~/work/reports` and the sign-in files above and
   starts `pocketagent-vault-save.service` (`pa-vault sync`, as the user `agent`) when one
   changes. A refreshed token is on the stick seconds later, so a pulled stick or a power
   cut loses little.
2. "Lock" in the vault menu and the start menu's "Shut down" run `pa-vault lock`: save,
   then delete the decrypted secrets and sign-in files. If the stick cannot be reached it
   says so and wipes anyway.
3. `pocketagent-vault-shutdown.service` runs `pa-vault lock` at every shutdown and
   reboot, however it was started.

`pa-vault` holds a lock (`flock`) while it saves, so these never write at the same time.

**Agent-guided setup.** The partition carries a Claude Code skill
(`.claude/skills/pocketagent-setup/SKILL.md`) and an `AGENTS.md` (with `CLAUDE.md` and
`GEMINI.md` importing it) that point other agents to the same steps. Open the drive in an
agent on your own computer and ask it to set up the stick. The agent may run `status`,
`reports list`, `version` and `help`; everything that takes or shows a secret the person
runs in a terminal of their own. `pocketagent-setup` enforces that: creating the vault or
changing the passphrase refuses unless standard input and output are a terminal, so a
passphrase is never printed into an agent's tool call, and every passphrase and token
prompt reads from the terminal without echo.

**Not built yet:** a check on real hardware that Windows and macOS mount the appended
partition (MVP work package 2), and the menu item on the stick that starts an agent with
the setup skill.

## Debloat an installed Windows

Design and reasons: [decision 0004](decisions/0004-debloat-inside-windows.md).

`debloat/` goes on the `POCKETAGENT` partition as is (`build.sh`; `check-iso.sh` checks it):
`pocketagent-debloat.ps1`, `Start-Debloat.cmd` (double-click; starts the script in Windows
PowerShell with `-ExecutionPolicy Bypass` for this run only) and `README.txt`. It runs inside
Windows, never from the stick's Linux.

1. It restarts itself elevated (UAC) in Windows PowerShell 5.1 when needed.
2. It checks every item of its list against the PC: `todo`, `done` or `absent` (an app that
   is not installed, a service that does not exist). Only `todo` items are offered, so a
   second run offers nothing that is done.
3. The person switches items by number; `i N` shows every package, registry value and
   service the item changes, with its value now. Then the plan, and "yes".
4. A restore point: System Protection on for the system drive (the Windows default), the
   24-hour limit on restore points lifted for this one call and put back, and a check that a
   new one exists. No restore point, no changes. `-NoRestorePoint` skips it for a test VM or a
   Windows Server; the plan says so.
5. Each item is applied, each change recorded with its value before and after, a failure
   recorded without stopping the rest. Then every item is checked again.
6. The log: a transcript and a JSON with every change, in `%ProgramData%\pocketagent\debloat`.
   Nothing is copied to the stick.

The list (`Get-DebloatCatalog` in the script; `-List` prints it with the state on a PC):

| Group | Items |
| --- | --- |
| Apps | Preinstalled Microsoft apps (Clipchamp, News, Weather, Solitaire, Tips, the Microsoft 365 hub, Teams personal, Copilot, ...) and promoted apps of other companies (Spotify, Disney+, TikTok, ...). Removed for every user and from the provisioned image. Media Player, Outlook, To Do, Phone Link, Xbox, Get Help and WhatsApp are off by default. |
| Ads | Suggestions and recommendations in Start and Settings, silent app installs, lock screen tips, the "finish setting up" screens, File Explorer notices, Bing results in Start search, the Widgets board. |
| Privacy | Diagnostic data at "required", tailored experiences, advertising ID, activity history, typing data. Recall (Copilot+ PCs) and the DiagTrack service are off by default. |

Never removed (`$ProtectedPackages`, checked by the tests): the Store, App Installer
(winget), Windows Security, Notepad, Terminal, Calculator, Photos, Paint, Snipping Tool,
Camera, the Xbox sign-in, frameworks and media codecs. Not done at all: the account (local
or Microsoft), OneDrive, Edge, drivers, files.

`-Only id,id` offers just those items; `-Yes` (only with `-Only`) skips the questions.

Tests: `debloat/tests/` (Pester 5, with fakes for everything Windows) and
PSScriptAnalyzer in the CI job `debloat`; the CI job `debloat-windows` runs the script on a
Windows runner in Windows PowerShell 5.1: `-List`, then registry items twice, and the second
run must find nothing to do.

## A fresh Windows from the stick

Design and reasons: [decision 0009](decisions/0009-fresh-windows-answer-file.md).
`pocketagent-setup windows` (at home) shows five choices, all on by default: remove
preinstalled apps, no ads, minimal diagnostic data, a local account, and ask at the first
sign-in. The Microsoft Store always stays. It writes `autounattend.xml` to the root of
`PA-WINDOWS`; `windows plan` prints it, `windows remove` deletes it. Filling the slot with a
newer Windows (`installers`) keeps it.

| Part | Where | What |
| --- | --- | --- |
| `setup/unattend.go` | Go, pure, tested | the choices, the plain-words summary, the answer file |
| `setup/unattend_cmd.go` | Go | the list, finding `PA-WINDOWS` by label (or `--to`), writing |
| `setup/unattend/pocketagent-firstlogon.ps1` | embedded in the binary, carried in the answer file | the first sign-in window: debloat with `-Only` the default items of the chosen groups, then a password |
| `debloat/pocketagent-debloat.ps1` | read from the `POCKETAGENT` drive, carried in the answer file | the debloat script of 0004, unchanged |

The answer file has no `windowsPE` settings (Windows Setup asks for the disk), a
`specialize` command that writes the scripts from its `<Extensions>` to
`C:\Windows\Setup\Scripts\pocketagent`, and in `oobeSystem` the local account (empty
password), the hidden online-account screens, `ProtectYourPC` 3 and the first sign-in
command.

Tests: `setup/unattend_test.go` (every choice, valid XML, never a disk, key or password,
the scripts come out as they went in), Pester in `setup/unattend/tests` (the item ids come
from the real debloat list and never touch a protected package), and the CI job
`unattend-windows`: on a Windows runner, the extract script writes the files and the first
sign-in script dry-runs in Windows PowerShell 5.1.

## The stick

Design and reasons: [decision 0003](decisions/0003-stick-layout.md). Written from the image,
the stick has the first three MBR slots; `pocketagent-setup layout` (at home, or
"Prepare the stick's free space" in the menu, which runs `pa-layout`) divides the rest:

| Where | Partition | File system | Purpose |
| --- | --- | --- | --- |
| slot 1 | the ISO image | ISO 9660 | the live system, written as is |
| slot 2 | the EFI partition inside the ISO | FAT | shim and grub, for UEFI boot |
| slot 3 | `POCKETAGENT`, 256 MiB | FAT32 | the vault, its setup tool and the encrypted reports (see "The vault") |
| slot 4, from 8 GiB | extended partition | | holds the logical partitions below |
| logical | `PA-WINDOWS`, 16 GiB | FAT32 | the Windows installer, `install.wim` split under 4 GiB |
| logical | `PA-LINUX1` to `PA-LINUX3`, 8 GiB each | FAT32 | one Linux installer each, booting with its own shim |
| logical | `PA-DATA`, the rest | exFAT | `models/` (local models), `isos/` (the downloaded ISOs) |

The first 8 GiB belong to the image: the layout writes nothing there but slot 4 in sector
0, and `check-iso.sh` checks that the image stays inside them and leaves slot 4 free.
Fewer Linux slots on a smaller stick (`--linux=N`); under 32 GB it refuses.

**How it is written.** On Linux and on the stick, `pocketagent-setup` writes the extended
boot records itself (sector 0 last, so a write that stops halfway changes nothing), tells
the kernel with `partx`, and formats with `mkfs.fat` and `mkfs.exfat`. On Windows it runs a
`diskpart` script, as administrator. macOS cannot make logical partitions: use the menu.

**Safety.** It works only on the disk under the `POCKETAGENT` drive it was started from:
a removable USB disk (on the stick: the boot disk) whose image is called `POCKETAGENT`,
with the FAT32 `POCKETAGENT` partition in slot 3 and slot 4 free. It shows the layout and
asks the person to type the disk's name; without a terminal it refuses. It keeps the
vault in memory, and afterwards checks that slots 1 to 3 and the vault are unchanged.

**After an image update** sector 0 is the image's own again and slot 4 is empty, but the
partitions at 8 GiB are untouched. `pocketagent-setup layout` finds them and puts slot 4
back without formatting anything. A layout from before `PA-WINDOWS` was 16 GiB is offered
again (`layout redo`): that erases the slots and `PA-DATA`, never the image zone.

Not built yet: persistence for `~/work` (roadmap M2), later a file on `PA-DATA` or a slot
of its own. `models/` is filled by the local model (below).

## Installers

Design and reasons: [decision 0007](decisions/0007-installers.md). No installer is in the
image; `pocketagent-setup installers` puts them on your own stick, at home or from the
stick's menu ("Installers", `pa-installers`) over the machine's network:

| Installer | Slot | Source and check | Secure Boot |
| --- | --- | --- | --- |
| Windows 11 | `PA-WINDOWS` | you download the ISO from Microsoft in your language; the tool checks the SHA-256 from that page | on: Microsoft's boot manager |
| Ubuntu LTS | a `PA-LINUX` slot | releases.ubuntu.com, `SHA256SUMS` signed by Ubuntu's CD image key | on: Ubuntu's shim |
| Debian stable | a `PA-LINUX` slot | cdimage.debian.org, `SHA256SUMS` signed by a Debian CD key | on: Debian's shim |
| Omarchy | a `PA-LINUX` slot | iso.omarchy.org, `.sha256` and the ISO's signature by the Omarchy key | **off**: the menu says so, you decide |
| anything else | a `PA-LINUX` slot | `installers add NAME --url URL --sha256 HASH`; you confirm the source | as its boot loader is signed |

The ISO stays in `PA-DATA/isos/` with its checksum, signature and source; its files are
copied into the slot (Windows' `install.wim` split under 4 GiB), and the slot's boot
loader's signature decides whether it is marked "needs Secure Boot off". pocketagent's grub
menu lists every filled slot as "Install: ..." and chainloads its own boot loader, which
the firmware checks; "Start an installer" in the running menu restarts into one through a
one-time choice on the `POCKETAGENT` partition. Nothing on the machine changes until you
tell the installer to install.

## The local model

Design and reasons: [decision 0008](decisions/0008-local-model.md). An agent can work on a
model that runs on the machine's own graphics card, without a network.

**What is in the image.** llama.cpp's `llama-server` with the Vulkan backend (its official
release, pinned with its checksum in `5050-pocketagent-llama.hook.chroot`, in
`/opt/llama.cpp`), and Mesa's Vulkan drivers: AMD (RADV), Intel (ANV) and NVIDIA (NVK, on
nouveau with NVIDIA's GSP firmware). Nothing outside Debian's signed kernel: no CUDA, so
Secure Boot stays on. No model: those are 3 to 20 GB and live on `PA-DATA`.

**The catalog** is `setup/models.list`: each model with its file, size, SHA-256, license
and the Hugging Face commit it is pinned to. `pocketagent-setup models` lists it, downloads
a model to `PA-DATA/models/` (resuming, kept only when the SHA-256 matches) and checks
models already there. At home: `pocketagent-setup models get gpt-oss-20b`.

**"Local model" in the menu** (`pa-model`):

1. mounts `PA-DATA` from the boot disk at `/run/pocketagent/data`;
2. reads the graphics card from `llama-server --list-devices` (and its kind from
   `vulkaninfo`) and the RAM, and shows each model with advice: fits, tight (a shorter
   context), partly (part on the CPU), too big; without a card the small model says
   "CPU ok";
3. downloads the model when it is missing and the machine is online, and checks it when it
   was not checked since it was written (`FILE.verified` records a check);
4. starts `pocketagent-llama.service`: `llama-server` as the user `agent`, on
   **127.0.0.1:8080 only**, with `--offline`, serving the model as `local`. It waits until
   the model answers and shows where its layers went.

While a model runs, the menu's status says so and the menu has "opencode, with the local
model" and "Codex CLI, with the local model". They start the agent through `pa-model
exec-agent`, with the provider from their config in `/etc/skel`:

| Agent | Config | Started as |
| --- | --- | --- |
| Codex CLI | `~/.codex/config.toml` (provider), `~/.codex/local.config.toml` (profile) | `codex --profile local` |
| opencode | `~/.config/opencode/opencode.json` | `opencode --model pocketagent-local/local` |

Their default stays the online provider. `pa-inventory` adds the graphics memory to its
GPU section.
