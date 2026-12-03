# pocketagent — your AI agent, on a stick

> Status: **idea**. Nothing to run yet. This repo holds the concept; the build comes later.

## The idea

A bootable USB stick that turns any PC into a ready-to-use AI-agent workstation.
Plug it in, boot, sign in with your own account at the agent provider of your choice,
and you're working — on a machine that isn't yours, without installing anything on it.

The stick is **agent-agnostic**: it should work with any terminal coding agent
(Claude Code, Codex CLI, Gemini CLI, opencode, …), picked at boot.

Typical uses:

- **Rescue & diagnostics** — inspect disks, read SMART data, collect hardware IDs,
  recover files, fix a broken boot — with an agent doing the legwork next to you.
- **Your agent anywhere** — a familiar, portable environment on a borrowed or fresh machine.
- **Installs** — carry an OS installer on the same stick and let the agent guide the setup.

## Principles

1. **Your account, no secrets on the stick.** You sign in at boot.
   No tokens, keys or personal data are baked into the image.
2. **Tasks come from your own account, not from a public repo.** After you sign in,
   the agent fetches what you want done from a private place you control.
   Nothing about your machines or clients ever lands somewhere public.
3. **Safe by default on someone else's hardware.** Identify every disk before touching it,
   ask before anything destructive (`dd`, `wipefs`, `mkfs`, …), never modify the stick
   itself, copy nothing off the machine unless asked.
4. **Reports stay local.** Findings go to a writable partition on the stick, so you can
   read them later on your own laptop.

## Rough shape

| Partition | Purpose |
| --- | --- |
| Live system | Read-only rescue Linux with one or more agent CLIs preinstalled |
| Workspace | Writable ext4: home, work dir, reports |
| (optional) Installer | e.g. a Windows or Linux installer |

Boot flow: boot → network → pick agent → sign in → load standing rules + current task → go.

## Open questions

- Base: SystemRescue vs. a custom Arch/Debian live image?
- Which agents to ship by default, and how to keep them up to date?
- Where tasks live and how the stick pulls them (per provider, or one neutral format)?
- Persistence: how much state survives between boots, and encrypted or not?
- Build tooling: a script that produces the image reproducibly, plus a one-command "write to stick".

## License

MIT — see [LICENSE](LICENSE). Not affiliated with any AI provider.
