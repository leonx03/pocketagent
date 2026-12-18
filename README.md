# pocketagent: your AI agent, on a stick

[![build](https://github.com/leonx03/pocketagent/actions/workflows/build.yml/badge.svg)](https://github.com/leonx03/pocketagent/actions/workflows/build.yml)

> Status: **early build.** The image configuration, the start menu and the disk guard are
> in place, and CI builds the ISO. It has not yet booted on real hardware; see the
> [roadmap](docs/roadmap.md).

A bootable USB stick that turns any PC into an AI-agent workstation. Plug it in, boot,
sign in with your own account at the agent provider of your choice, and you're working,
on a machine that isn't yours, without installing anything on it.

- **Boots with Secure Boot on.** Built on Debian 13 with Debian's signed shim, grub and
  kernel, so it starts on the locked-down PCs where other rescue sticks need Secure Boot
  turned off. ([why](docs/decisions/0001-debian-live-build.md))
- **Agent-agnostic.** Claude Code, Codex CLI, Gemini CLI and opencode are on the stick; you
  pick one at boot. Adding one is a line in [`agents.list`](live/config/includes.chroot/etc/pocketagent/agents.list).
- **Safe on someone else's hardware.** Every disk of the machine starts read-only at the
  block layer. Only the person at the keyboard can make one writable, and every agent
  follows [the same rules](live/config/includes.chroot/etc/pocketagent/AGENTS.md):
  identify, diagnose read-only, ask before every write.
- **No secrets in the image.** The ISO is the same for everyone. Your own sign-ins go in an
  encrypted vault on your stick, set up on your own computer; without one you sign in at
  boot.

Typical uses:

- **Rescue and diagnostics:** inspect disks, read SMART data, collect hardware IDs,
  recover files, fix a broken boot, with an agent doing the legwork next to you.
- **Your agent anywhere:** a familiar environment on a borrowed or fresh machine.
- **Installs** (planned): carry an OS installer on the same stick and let the agent guide the setup.

## Try it

### Get an image

Every push to `main` builds an ISO: open the latest
[build run](https://github.com/leonx03/pocketagent/actions/workflows/build.yml) and download
the `pocketagent-iso` artifact. Or build it yourself:

```sh
scripts/build.sh --container      # anywhere with Docker or Podman
scripts/build.sh                  # on Debian 13, after scripts/install-build-deps.sh
scripts/check-iso.sh out/pocketagent-*-amd64.iso
```

### Try it in a VM first

```sh
scripts/test-vm.sh out/pocketagent-*-amd64.iso --disk    # UEFI, Secure Boot on, a spare disk
```

### Write it to a stick

The image is a hybrid ISO: write it to the whole stick as is. **This erases the stick.**

- Linux: `sudo dd if=pocketagent-…-amd64.iso of=/dev/sdX bs=4M conv=fsync status=progress`
- Windows: [`scripts/write-stick.ps1`](scripts/write-stick.ps1) checks the image, offers only
  USB disks, and reads the stick back afterwards:

  ```powershell
  powershell -ExecutionPolicy Bypass -File scripts\write-stick.ps1 -Image pocketagent-…-amd64.iso
  ```

  Or [Rufus](https://rufus.ie), and choose **DD image mode** when it asks.

### At the machine

Boot from the stick (often F12, F11, Esc or F8 at power-on). A menu opens:

1. **Network:** connect to Wi-Fi if the machine is not on a cable.
2. **Pick an agent.** It asks you to sign in. Press **F11** (on some laptops Fn+F11) to
   see its sign-in link as a QR code, and scan it with your phone.
3. Work. The machine's disks are read-only. When the agent needs to write to one, switch
   to a second console with **Alt+F2** and run `sudo pa-diskguard allow /dev/DISK`.

Reports go to `~/work/reports`. Until persistence lands ([M2](docs/roadmap.md)), copy
them off before you shut down: everything is in RAM.

## Principles

1. **Your account, no secrets in the image.** No tokens, keys or personal data are baked
   into the image. You sign your agents in once, on your own computer with your own
   browser; the sign-ins live only in an encrypted vault on your stick, unlocked with your
   passphrase on the target machine.
   ([decision 0002](docs/decisions/0002-encrypted-vault.md); Claude Code and API keys today)
2. **Tasks come from your own account, not from a public repo.** After you sign in,
   the agent fetches what you want done from a private place you control. *(planned)*
3. **Safe by default on someone else's hardware.** Identify every disk before touching it,
   ask before anything destructive, never modify the stick itself, copy nothing off the
   machine unless asked.
4. **Reports stay local.** Findings go to the stick, so you can read them later on your
   own laptop. *(planned: persistence)*

## Documentation

- [Architecture](docs/architecture.md): boot flow, agents, the safety model
- [Roadmap](docs/roadmap.md)
- [Hardware tests](docs/hardware.md): which machines it has booted on
- [Prior art](docs/research.md): what exists, what pocketagent learns from it
- [Encryption research](docs/research-encryption.md): how tokens on the stick are protected
- [Decisions](docs/decisions/)
- [Contributing](CONTRIBUTING.md)

## License

MIT, see [LICENSE](LICENSE). Not affiliated with any AI provider.
