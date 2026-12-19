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
- [ ] **Installers ready on the stick** (owner's wish, 2026-12-18): Windows, Omarchy,
  Ubuntu, Debian and others already on the stick, so "Install ..." in the menu works without
  waiting for a download. They are put there on your own computer, like the vault
  (`pocketagent-setup installers`): the public image never carries them, and Windows comes
  from Microsoft to you. A 128 GB stick has over 100 GB free for them. To decide:
  - The layout: an installer partition in the free space, keeping the vault partition.
    Windows needs its own FAT32 partition (with `install.wim` split under 4 GiB); Linux ISOs
    that can boot from a file (Ubuntu and Debian live images can) stay plain files.
  - How each one boots with Secure Boot on: Windows through Microsoft's own signed boot
    loader from the firmware boot menu, the Linux ones through their own signed shim. Find
    out per installer; one that needs Secure Boot off (check Omarchy) says so, and the
    person decides. The stick never turns Secure Boot off itself.
  - Each ISO checked against its checksum (and signature where the project publishes one),
    at download and again before it boots.
- [ ] **Download one on the machine instead**, the second route: the stick is online
  anyway, so an installer that is not on the stick, or a newer version, is fetched from
  its official source on the spot and checked the same way.
- [ ] **Last resort: the agent finds one.** For an installer that is in neither list, the
  agent searches the official download and its checksum online; the person confirms the
  source before anything is written.
- [ ] **A fresh Windows that comes debloated**: the stick's Windows installer adds an
  `autounattend.xml` and a first-logon script you choose: remove preinstalled apps, minimal
  telemetry, a local account if you want one, no ads in Start. Every item visible and
  optional, nothing hidden.
- [ ] **Debloat an installed Windows**: a PowerShell script on the `POCKETAGENT` drive, run
  inside Windows (changing a Windows install offline from Linux is fragile). Shows what it
  will remove and asks first; makes a restore point.

## M5: comfort and reach

- [ ] Sign in from the phone: QR code for the agent's sign-in link
- [ ] Nicer console (kmscon), tmux with the agent and a shell side by side
- [ ] **A menu that looks designed** (owner, 2026-12-18): today's whiptail boxes become a TUI
  in Go: a status bar, the menu on the left, content on the right, tables with advice
  badges. The scripts keep the logic; the TUI calls them. Whiptail stays as the rescue menu.
  No desktop or browser kiosk.
  - [x] `pa-menu` on the plain console in 16 colours, no framework (decision 0010)
  - [ ] Tables in the pane: the model list with its advice, the workshop's verdicts
  - [ ] Truecolor and a bundled font on kmscon, where a graphics driver runs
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
  - [x] Tailscale from the menu, on only when you turn it on (decision 0005), and remote
    help through it: shields down only while remote help is on.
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
  - **You pick the model**, from a list in the menu. Next to each one an advice from the
    card's memory (`pa-inventory` knows the card): fits, tight (a shorter context), or too
    big (runs partly on the CPU, slowly). No card: the small CPU models are marked as the
    ones that work.
  - **gpu-unlock** ([Zagitta/gpu-unlock](https://github.com/Zagitta/gpu-unlock), checked
    2026-12-18) lifts GeForce RTX 20/30/40 tensor cores to full FP16/BF16/TF32 rate. Not in
    the image, and not soon:
    - for this use it barely helps: its own numbers give llama.cpp with quantized GGUF
      0 to 15%, and no change to token generation, which is what you wait for;
    - it needs NVIDIA's own driver and an out-of-tree kernel module, so the CUDA route
      with your own Secure Boot key (MOK), not the Vulkan default;
    - it builds GPU firmware from NVIDIA's driver, which a public image may not carry;
    - it changes the state of a card in someone else's machine until power off.
    If the CUDA route comes, it can be an opt-in step you build on your own stick, never a
    default.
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
