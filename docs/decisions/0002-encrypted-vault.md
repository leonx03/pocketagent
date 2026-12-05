# 0002: Sign in once, keep it in an encrypted vault on the stick

- Status: accepted
- Date: 2026-12-05

## Context

Signing in through a browser at every boot is the biggest friction in practice: the stick
runs from RAM, so every sign-in is gone after a reboot, and a sign-in link on a text console
is awkward to get to a phone. The owner of a stick wants to sign in once and have the agent
ready at every boot.

That means a secret on the stick: an OAuth token or API key that lets anyone holding it use
the owner's account. A stick gets lost, lent out and plugged into strangers' machines.

## Decision

The **image** stays free of secrets: the ISO on GitHub is the same for everyone. Each owner
can add an **encrypted vault** to their own stick:

- **A LUKS2 partition** in the free space after the image, created from the menu ("Set up
  this stick"). It touches only the stick and asks first.
- **It holds the agent user's whole home directory**: every agent's sign-in (`~/.claude`,
  `~/.claude.json`, `~/.codex`, `~/.gemini`, `~/.local/share/opencode`, ...), `~/work` and
  the reports. Persisting the whole home keeps it agent-agnostic: a new agent needs no list
  of credential paths.
- **Unlocked after boot, from the menu**, not in the initramfs. The live system boots the
  same with or without a vault; the menu asks to unlock it before any agent starts and
  mounts it over `/home/agent`. "Lock" in the menu, or shutting down, closes it.
- **Two ways to unlock**, both enrolled with `systemd-cryptenroll`:
  - **A passphrase**, at least five random words that the menu generates and shows once.
    LUKS2 with Argon2id makes guessing it offline infeasible.
  - **Optional: a FIDO2 security key** (YubiKey and similar) with a PIN. The key limits PIN
    attempts itself, so a short PIN is safe, and the vault cannot be opened without the
    physical key.
  - Plus a **recovery key**, shown once at setup, to write down.
- **Signing in** happens once per agent, the normal way (browser link, with the QR code from
  the MVP), and lands in the vault. For Claude Code there is a shortcut: run
  `claude setup-token` on your own computer and paste the long-lived token into the menu
  ("Add a token"); it is stored in the vault and given to Claude Code at start.

## What it protects, and what it does not

| Situation | Protected? |
| --- | --- |
| The stick is lost or stolen while switched off | **Yes**: without the passphrase, or the security key and its PIN, the vault is random data. |
| Someone copies the stick and tries passphrases offline | **Yes**, given a passphrase of five random words or more. Not with a short PIN, which is why short PINs are only allowed with a security key. |
| The stick is booted on a machine with tampered firmware or a hardware keylogger | **No**: the passphrase can be captured as it is typed. A security key helps: a captured PIN is useless without the key. |
| The agent, while running, is tricked by content on the machine it is diagnosing (prompt injection) into reading its own token | **No**: the token has to be readable by the agent's process, so the agent's own tools can read it too. The rules forbid printing or sending tokens; the limits below bound the damage. |
| Someone uses the machine while the vault is unlocked | **No**: lock the vault or shut down when you walk away. |

Limits that bound the damage of a leaked token:

- Prefer tokens you can revoke on their own: a dedicated API key, or Claude Code's
  `setup-token`, rather than a full browser session.
- For API keys, set a spending limit at the provider.
- Keep a lost-stick checklist: revoke each key or token and sign out all sessions at every
  provider whose agent was signed in. To be written per provider and verified.

## Alternatives considered

- **Plain token files on the stick**: anyone who finds the stick has the account. Rejected.
- **live-boot's own encrypted persistence** (unlocked in the initramfs): standard Debian,
  but it asks for the passphrase before the menu exists, has no FIDO2 support in Debian's
  initramfs-tools, and makes a broken vault a boot problem. Unlocking after boot keeps the
  system bootable whatever happens to the vault.
- **TPM**: the TPM belongs to the machine, and the stick moves between machines. Not usable.
- **A hardware-encrypted stick with a keypad** (IronKey, Apricorn): works with pocketagent
  as is, and some owners may prefer it. Not something the project can require.

## Open questions

- **Reports:** inside the vault they are encrypted, but Windows cannot open LUKS. Either an
  "export report" step to a small plain exFAT partition, or keep only non-sensitive reports
  there. Reports can name a customer's machines, so encrypted is the safe default.
- **Auto-lock** after a period without input.
- **Exact revocation steps** per provider, for the lost-stick checklist.

## Consequences

- The README principle changes from "no secrets on the stick" to "no secrets in the image;
  your own sign-ins only in an encrypted vault on your own stick".
- Packages: `systemd-cryptsetup` and `libfido2-1` join the image.
- The disk guard already skips the stick, so the vault needs no exception.
- The vault replaces MVP work package 6 ("Reports on the stick").
