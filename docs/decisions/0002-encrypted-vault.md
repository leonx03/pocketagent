# 0002: Sign in once, on your own computer; keep it in an encrypted vault on the stick

- Status: proposed (revised 2026-12-05: setup moves from the booted stick to the owner's own computer)
- Date: 2026-12-05

## Context

Signing in through a browser at every boot is the biggest friction in practice: the stick
runs from RAM, so every sign-in is gone after a reboot, and a sign-in link on a text console
on a stranger's machine is awkward to get to a phone.

The owner wants to do the setup **on their own computer**, with its normal browser and
password manager: plug the stick in, choose a passphrase, sign the agents in. Then, on the
target machine, boot the stick, type the passphrase, and the agent is ready.

That means a secret on the stick: an OAuth token or API key that lets anyone holding it use
the owner's account. A stick gets lost, lent out and plugged into strangers' machines. And
the vault has to be written from Windows and macOS (setup) as well as from the live system
(refreshed tokens, reports), without installing anything on the owner's computer.

## Decision

The **image** stays free of secrets: the ISO on GitHub is the same for everyone.

### The stick

The build appends a small **FAT32 partition labelled `POCKETAGENT`** (256 MiB) to the ISO
image (`xorriso -append_partition`). Written to a stick as is, it shows up as a drive in
Windows, macOS and Linux. It holds:

```
POCKETAGENT/
  setup/                      pocketagent-setup for Windows, macOS and Linux
  vault/identity.age          the vault key, encrypted with your passphrase
  vault/recipient.txt         the matching public key (not secret)
  vault/secrets.age           tokens, API keys and agents' credential files
  reports/*.md.age            reports, each encrypted
```

### The vault: age

Files are encrypted with [age](https://age-encryption.org), a small, audited format with a
Go library, a Windows binary and a Debian package:

- A random **age key** (X25519) is the vault key. It is stored only encrypted with your
  passphrase (age's scrypt mode), in `identity.age`.
- Everything else is encrypted **to the public key**. So the live system can write back
  refreshed tokens and new reports **without asking for the passphrase again**, and
  without ever writing the passphrase anywhere.
- The passphrase is at least five random words; the setup tool offers to generate one.
  Optional later: a FIDO2 security key through an age plugin.

### On your own computer: `pocketagent-setup`

One program, built in CI for Windows, macOS and Linux, shipped in the release and on the
`POCKETAGENT` partition itself, so the stick carries its own setup tool. No install, no
admin rights: it only writes files on the stick.

1. **Create the vault**: choose or generate the passphrase.
2. **Sign agents in**, with your normal browser:
   - **Claude Code**: runs `claude setup-token` on your computer if Claude Code is
     installed there, and stores the long-lived token; otherwise you paste one.
   - **Codex, Gemini CLI, opencode**: an API key you paste, or the credential file of
     their own sign-in on your computer, copied in with your OK.
3. **Read reports** from the target machines: decrypts them into a temporary folder.
4. Change the passphrase, remove a token, show which agents are signed in.

### On the target machine

1. The menu finds the `POCKETAGENT` partition and asks for the passphrase.
2. The vault key and the secrets are decrypted into RAM only (`/run/pocketagent`, mode
   0700). Each agent starts with its token as it expects it (an environment variable such
   as `CLAUDE_CODE_OAUTH_TOKEN`, or its credential file in the home directory).
3. When an agent refreshes its own token, the new one is encrypted back to the stick when
   you lock or shut down. Reports in `~/work/reports` are encrypted to the stick as they
   are written.
4. "Lock" in the menu, or shutting down, wipes the decrypted copies from RAM.
5. No vault on the stick, or a forgotten passphrase: the menu falls back to signing in the
   normal way, and the stick works as before.

## What it protects, and what it does not

| Situation | Protected? |
| --- | --- |
| The stick is lost or stolen | **Yes**: without the passphrase the vault and reports are random data. File names and sizes are visible. |
| Someone copies the stick and tries passphrases offline | **Yes**, with a passphrase of five random words or more (age's scrypt makes each guess slow). Not with a short password, which is why the tool generates one. |
| The stick is booted on a machine with tampered firmware or a hardware keylogger | **No**: the passphrase can be captured as it is typed. A FIDO2 key (later) helps. |
| The agent, while running, is tricked by content on the machine it diagnoses (prompt injection) into reading its own token | **No**: the token has to be readable by the agent's process, so its tools can read it too. The rules forbid printing or sending tokens; the limits below bound the damage. |
| Someone uses the target machine while the vault is unlocked | **No**: lock or shut down when you walk away. |
| `pocketagent-setup` runs on a computer you don't trust | **No**: the tokens pass through that computer. Run setup only on your own. |

Limits that bound the damage of a leaked token:

- Prefer tokens you can revoke on their own: Claude Code's `setup-token`, or a dedicated
  API key, rather than a copied browser session.
- For API keys, set a spending limit at the provider.
- A lost-stick checklist: revoke each key or token at every provider whose agent was signed
  in. To be written per provider and verified.

## Alternatives considered

- **A LUKS partition, unlocked after boot** (the first version of this decision): strong,
  but Windows and macOS cannot create or open LUKS, so setup would have to happen on the
  booted stick. Rejected for that reason.
- **VeraCrypt or BitLocker To Go**: VeraCrypt needs an install with admin rights on the
  owner's computer; BitLocker To Go cannot be created on Windows Home. Rejected.
- **Plain token files on the stick**: anyone who finds the stick has the account. Rejected.
- **TPM**: the TPM belongs to one machine; the stick moves between machines. Not usable.
- **A hardware-encrypted stick with a keypad** (IronKey, Apricorn): works with pocketagent
  as is. Not something the project can require.

## Consequences

- The README principle becomes "no secrets in the image; your own sign-ins only in an
  encrypted vault on your own stick, set up on your own computer".
- The build appends the `POCKETAGENT` partition; `check-iso.sh` checks it.
- `age` joins the image; `pocketagent-setup` is a new Go program in `setup/`, built in CI.
- Reports become readable on the owner's computer through `pocketagent-setup`, which
  answers the earlier question of encrypted reports versus reports Windows can open.
- The partition is fixed at 256 MiB in the image; a bigger one is a later option.
- To verify on real hardware (MVP work package 2): that Windows and macOS mount the
  appended FAT32 partition of the hybrid image.
- The vault replaces MVP work package 6 ("Reports on the stick").
