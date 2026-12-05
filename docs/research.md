# Prior art

What already exists for "an AI agent on a USB stick", what pocketagent learns from it, and
where it goes further. Researched December 2026; star counts and dates are from then.

## Bootable systems with an agent

| Project | Base | What it does | State (Dec 2026) |
| --- | --- | --- | --- |
| [agentic-rescue](https://github.com/2342-ai/agentic-rescue) | NixOS | opencode, Claude Code and Codex on a rescue system; a 16 KiB config slot in the ISO for the key, written in the browser; sign-in through a QR code on the phone; optional offline 4B model | One maintainer, 17 commits, 1 star, ~78 downloads; MIT. Also a storefront for a commercial key service |
| [system-rescuer](https://github.com/binarybusiness/system-rescuer) | Arch | Repairs Linux machines that no longer boot; strongest safety model (below); signed images; demo video | 0 stars; GPL-3.0. No Secure Boot, no legacy BIOS |
| [clix](https://github.com/jscottmiller/clix) | NixOS | Boots into a Sway desktop with Claude Code; LUKS-encrypted persistent home; FAT32 partition readable from Windows | 42 stars; MIT. Permissive: passwordless sudo, many pre-approved commands |
| [rescue-iso](https://github.com/FabianUntermoser/rescue-iso) | SystemRescue | SystemRescue plus SSH, ZeroTier and the pi coding agent | 0 stars; author: "no real repair yet" |
| [MANX](https://github.com/MTG-Thomas/manx) | own | Rescue toolkit with a menu, a CLI and an agent harness; offline Windows repair | 0 stars, active; AGPL-3.0 |
| Claude Code OS, ClaudiOS | Mint / Ubuntu | Boot straight into Claude Code (and Codex) | Blog posts, small projects |

## Portable folders (no boot)

[portable-agent-usb](https://github.com/bnovik0v/portable-agent-usb) and
[OpenClaude-Portable](https://github.com/rainman74/OpenClaude-Portable) carry the agent CLIs
in a folder and run them on the host OS. Useful where the machine will not boot from USB.

## Offline LLMs on a stick

Several projects (USB-AI, Portable-AI-USB, BM_SmallLM) carry llama.cpp or Ollama with small
models. Workable for reading logs, slow for agent work. A fallback, not the main path.

## What pocketagent takes from them

- **Read-only at the block layer until a person allows writes** (system-rescuer). A hard
  limit beats relying on the model's judgement. → `pa-diskguard`.
- **One rules file every agent reads** (agentic-rescue's `AGENTS.md`). → `/etc/pocketagent/AGENTS.md`,
  linked into the agent's folder as `AGENTS.md`, `CLAUDE.md` and `GEMINI.md`.
- **Mount read-only without journal replay**, and stop at a failing disk (system-rescuer).
- **Sign in from the phone** (agentic-rescue's QR handoff). On the roadmap.
- **A Windows-readable partition** for settings and reports (clix). On the roadmap.
- **Test in a VM first, sign the images** (system-rescuer, agentic-rescue).

## Where pocketagent goes further

1. **Secure Boot on.** SystemRescue, Arch and NixOS images do not boot with Secure Boot
   enabled unless you enrol your own keys. On a borrowed PC you often cannot turn it off.
   pocketagent uses Debian's signed shim, grub and kernel, so it boots like any Debian
   live image. See [decisions/0001](decisions/0001-debian-live-build.md).
2. **Your own sign-in, nothing baked in.** Every agent signs in with your own account at
   boot, as it does on any machine. No key in the image, no key service in between.
3. **Tasks from your own account.** No project fetches the task from a private place the
   owner controls. Planned.
4. **Windows machines.** Most projects target Linux. Diagnosing Windows (BitLocker, NTFS,
   SMART, hardware IDs) from the stick is a first-class use. Planned playbooks.

## Sources

[agentic-rescue](https://github.com/2342-ai/agentic-rescue) ·
[system-rescuer](https://github.com/binarybusiness/system-rescuer) ·
[clix](https://github.com/jscottmiller/clix) ·
[rescue-iso](https://github.com/FabianUntermoser/rescue-iso) ([blog](https://fabianuntermoser.com/blog/rescue-iso-ssh-pi-agent)) ·
[MANX](https://github.com/MTG-Thomas/manx) ·
[Hackaday on live ISOs for agents](https://hackaday.com/2026/03/05/a-live-iso-for-those-vibe-coding-experiments/) ·
[SystemRescue and Secure Boot](https://forums.system-rescue.org/t/cannot-boot-into-systemrescue-with-secure-boot-enabled/42) ·
[Debian SecureBoot wiki](https://wiki.debian.org/SecureBoot)
