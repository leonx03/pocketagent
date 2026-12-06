# Roadmap

Each milestone ends in something you can boot and use. The first release is planned in
detail in [mvp.md](mvp.md); it takes M0 and M1 and pulls in parts of M2, M4 and M5.

## M0: a bootable image (now)

- [x] Debian 13 live-build configuration with Secure Boot required
- [x] Pinned Node.js LTS; Claude Code, Codex CLI, Gemini CLI and opencode
- [x] Start menu: network, disks, agents, shell
- [x] Disk guard: every disk of the machine read-only until a person allows it
- [x] Rules for the agent (`AGENTS.md`)
- [x] CI builds the ISO and checks the Secure Boot chain and contents
- [x] First green CI build
- [ ] Boots in QEMU with Secure Boot on (`scripts/test-vm.sh`)
- [x] Boots on real hardware with Secure Boot on: a Windows desktop ([hardware.md](hardware.md))
- [ ] Boots on a Windows laptop (Wi-Fi) and on an older BIOS machine

## M1: first release

- [ ] Release workflow: tag → ISO, checksum and signature on GitHub Releases
- [ ] `scripts/write-stick.sh` (Linux) and a Windows guide (Rufus in DD mode)
- [ ] Boot test in CI: QEMU with Secure Boot, the menu appears on the serial console
- [ ] Demo video: boot, sign in, diagnose a disk

## M2: a stick that remembers

- [ ] Persistence partition for `~/work` and sign-ins (live-boot persistence, optional LUKS)
- [ ] FAT32 data partition readable from Windows: Wi-Fi, keyboard layout, reports
- [ ] Reports land on the stick, readable on your own laptop

## M3: tasks from your own account

- [ ] After sign-in, fetch the task and standing rules from a private place you control
  (a private repository or gist first)
- [ ] One neutral task format, independent of the agent

## M4: Windows machines

- [ ] Playbooks: BitLocker (recovery key typed by the person), NTFS with Fast Startup,
  SMART and hardware IDs, Windows boot repair
- [ ] Optional Windows installer on the stick

## M5: comfort and reach

- [ ] Sign in from the phone: QR code for the agent's sign-in link
- [ ] Nicer console (kmscon), tmux with the agent and a shell side by side
- [ ] Follow along over SSH or the LAN
- [ ] **Your own tailnet**: once set up, the stick joins your Tailscale network on its own
  after the vault is unlocked, wherever you plug it in. You (or an agent on your own
  computer) then reach it with `tailscale ssh`, without opening a port on a network that is
  not yours. To decide when it is built:
  - The Tailscale node state, or a tagged, pre-approved auth key, lives in the encrypted
    vault ([decision 0002](decisions/0002-encrypted-vault.md)), never in the image. A lost
    stick is revoked in the Tailscale admin console.
  - The stick never advertises or accepts subnet routes and is no exit node, so the host
    machine's network stays out of your tailnet. A tag such as `tag:pocketagent` with
    tight ACLs limits who may connect.
  - On after setup, with a menu item to turn it off and its state in `pocketagent status`.
  - Tailscale itself pinned and checked like Node.js: a fixed version from
    pkgs.tailscale.com with its checksum.
- [ ] Offline fallback: a small local model through llama.cpp
- [ ] **Update the stick from its own menu**: boot into RAM (`toram`) so the stick is free,
  download the latest release from GitHub, check its checksum and signature, and write it
  over the stick, keeping the vault partition. No second computer needed.

## Ongoing

- [ ] Reproducible builds: Debian snapshot date, pinned agent versions
- [ ] Narrow the agent's root: no blanket sudo, an audited set of root commands
- [ ] Keyboard layouts and languages at boot
