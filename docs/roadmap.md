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
- [ ] **Download the installer on the machine itself** (owner's idea, 2026-12-18): the stick
  is online anyway, so instead of bringing an ISO, pick "Install Windows" in the menu and
  it fetches the official ISO from Microsoft (edition and language chosen in the menu),
  checks it, and prepares it on a partition of the stick. The stick ships no Windows files;
  you download them yourself, as on microsoft.com. To decide:
  - Where it goes: the free space on the stick (a 128 GB stick has over 100 GB unused) as
    an installer partition, made at first setup, keeping the vault partition.
  - How it boots: through the firmware boot menu, with Microsoft's own signed boot loader,
    so Secure Boot stays on.
  - Microsoft's download page has no stable API; the link step must fail clearly, with the
    manual route (download it yourself, then `add-windows.sh`) as fallback.
- [ ] **A fresh Windows that comes debloated**: the menu's installer adds an
  `autounattend.xml` and a first-logon script you choose: remove preinstalled apps, minimal
  telemetry, a local account if you want one, no ads in Start. Every item visible and
  optional, nothing hidden.
- [ ] **Debloat an installed Windows**: a PowerShell script on the `POCKETAGENT` drive, run
  inside Windows (changing a Windows install offline from Linux is fragile). Shows what it
  will remove and asks first; makes a restore point.
- [ ] **Other installers from the same menu**, downloaded the same way: Omarchy (the owner's
  first wish), Debian, Ubuntu, Fedora. Each one's checksum (and signature where the project
  publishes one) checked before it is used. Find out per installer whether it boots with
  Secure Boot on; if not, the menu says so and the person decides. The stick never turns
  Secure Boot off itself.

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
- [ ] **A local model on the machine's own graphics card** (owner's idea, 2026-12-18):
  llama.cpp's `llama-server` on the stick, a model sized to the card's memory, and the
  agents pointed at it (opencode and Codex take an OpenAI-compatible endpoint). Works
  offline and keeps data on the machine. To decide:
  - **Drivers and Secure Boot.** The Vulkan backend runs on AMD and Intel through Mesa, and
    on recent NVIDIA cards through Mesa's NVK, all with Debian's signed kernel: Secure Boot
    stays on. CUDA needs NVIDIA's own kernel module, which Debian does not sign; that means
    enrolling your own key (MOK) on every machine, so not by default.
  - **Where the model lives**: on the stick's free space (a 7 to 30 GB file), or downloaded
    at boot from a source you set in the vault. Checked by its checksum either way.
  - **Picking the model**: `pa-inventory` already knows the card and its memory; the menu
    offers the largest model that fits, or CPU-only with a small one when there is no card.
- [ ] **Update the stick from its own menu**: boot into RAM (`toram`) so the stick is free,
  download the latest release from GitHub, check its checksum and signature, and write it
  over the stick, keeping the vault partition. No second computer needed.

## M6: hardware workshop

The owner's ideas of 2026-12-18. `pa-inventory` (MVP work package 5) is the base: it
already reports model, CPU, RAM, disks with SMART, battery and network adapters.

- [ ] **Health check**: one screen with a verdict per part (good, watch, replace) and why:
  SMART and NVMe health and wear, memory errors (EDAC), temperatures at idle, battery wear,
  firmware updates available (`fwupdmgr get-updates`, read-only), and Windows' own error
  log when its disk is readable. Read-only, like the inventory.
- [ ] **Stress tests**, chosen per part, each with a time limit and a temperature limit
  that stops it, and a short report:
  - CPU and cooling: `stress-ng`, with temperatures and clock speed logged (throttling).
  - Memory: `memtester` from the live system; a full memtest86+ from the boot menu where it
    boots with Secure Boot on.
  - Graphics card: a Vulkan load test, with temperatures.
  - Disks: read speed and a full read-only surface scan (`fio --readonly`, `badblocks`
    without `-w`). Never a write test on the machine's disks; the disk guard stays on.
- [ ] **Compare with what it should be**: the inventory against the model's spec sheet, so a
  swapped part, a missing RAM module or a slow link (PCIe, SATA speed) shows up.

## Ongoing

- [ ] Reproducible builds: Debian snapshot date, pinned agent versions
- [ ] Narrow the agent's root: no blanket sudo, an audited set of root commands
- [ ] Keyboard layouts and languages at boot
