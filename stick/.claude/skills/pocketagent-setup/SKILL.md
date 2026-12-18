---
name: pocketagent-setup
description: Set up or check the encrypted vault on a pocketagent stick (this drive, POCKETAGENT), sign agents in for it, and read the reports the stick brought back. Use when the person asks to set up the stick, its vault, its sign-ins or passphrase, or to read its reports.
---

# Setting up a pocketagent stick

This drive is the POCKETAGENT partition of a pocketagent stick
(https://github.com/leonx03/pocketagent). It carries an encrypted vault with the person's
sign-ins, the reports the stick wrote on other machines, and `pocketagent-setup`, the only
program that touches the vault. Your job is to guide the person through it. Design:
docs/decisions/0002-encrypted-vault.md in that repository.

## The rule that comes first: secrets never pass through you

- **Never ask for, accept, read, print or store a passphrase, token or API key.** Not in
  the chat, not in a file, not in a command line, not through `--stdin`.
- The person types every secret into `pocketagent-setup`'s own prompt, in **a terminal
  window of their own**, not through your tools. The program refuses to create a vault or
  show a passphrase without a terminal, so running those steps yourself will not work.
- If the person pastes a secret into the chat anyway: say so, do not repeat it, and ask
  them to revoke it at the provider and make a new one.
- Do not open, copy, decode or upload anything under `vault/` or `reports/`. Everything
  there is encrypted; you have no reason to touch it.

## Where the program is

The drive's root has `POCKETAGENT.txt` and a `setup/` folder:

| System | Program |
| --- | --- |
| Windows | `setup\pocketagent-setup-windows-amd64.exe` |
| macOS, Apple silicon | `setup/pocketagent-setup-macos-arm64` |
| macOS, Intel | `setup/pocketagent-setup-macos-amd64` |
| Linux | `setup/pocketagent-setup-linux-amd64` |

Below, `pocketagent-setup` means that program, with the full path to it. It finds the
stick from where it lives; elsewhere add `--stick DRIVE`.

## What you may run yourself

These show no secrets: `pocketagent-setup status`, `pocketagent-setup reports list`,
`pocketagent-setup version`, `pocketagent-setup help`. Start with `status`.

## Steps

1. **Check.** Run `status`. It says whether there is a vault, which tokens and keys it
   holds (`Secrets:`), which agents' own sign-in files it keeps (`Sign-ins:`), and how
   many reports are on the stick.
2. **Create the vault** (no vault yet). Ask the person to open a terminal window of their
   own and run `pocketagent-setup` without arguments. On Windows a double click on the
   `.exe` in Explorer is enough (if SmartScreen warns, "More info", then "Run anyway").
   It shows a passphrase of six random words **once**: they write it down or put it in
   their password manager, then type it back. Without it the vault cannot be opened by
   anyone; there is no reset. `init --own` takes a passphrase of their own instead (five
   words or more).
3. **Sign in Claude Code.** The same guided run offers it. If Claude Code is installed on
   this computer, it runs `claude setup-token`: the browser opens, they sign in, and the
   terminal shows a long-lived token (`sk-ant-oat01-...`), which they paste into the
   program's prompt. Without Claude Code here: run `claude setup-token` on a computer that
   has it, then `pocketagent-setup add claude`. Afterwards: clear the clipboard.
4. **Other agents** (optional), each with `pocketagent-setup add NAME` in their terminal:
   `openai` (Codex CLI, opencode), `gemini` (Gemini CLI), `anthropic` (opencode). Suggest a
   key made for the stick alone, with a spending limit at the provider, so it can be
   revoked on its own.
5. **Check again.** Run `status` and tell the person what is set up.
6. **On the target machine** (tell them, nothing to do here): boot the stick, type the
   passphrase when the menu asks, and the agents start signed in. Sign-ins an agent
   refreshes, and sign-ins made on the stick while the vault is unlocked, are saved back
   to the vault, encrypted. Reports the agent writes there are encrypted to the stick as
   they are written. "Lock" in the menu, or shutting down, wipes the decrypted copies.

## Reading the reports

`reports list` shows which reports are on the stick, newest first. To read them the person
runs `pocketagent-setup reports` in their own terminal and types the passphrase; it
decrypts the reports into a new folder, prints where, and opens it (Explorer, Finder). If
the person then asks you to go through them, read them from that folder, and remind them
to delete it when done: the reports are plain text there.

## Other tasks (the person runs them)

- Change the passphrase: `pocketagent-setup passwd`.
- Remove a token or key: `pocketagent-setup remove NAME`.
- A lost stick: revoke every token and key that was on it, at each provider (Claude Code:
  claude.ai, Settings; API keys: the provider's console). The vault itself holds; this is
  in case the passphrase was weak or seen.
- A forgotten passphrase: the vault cannot be opened. Delete the `vault` folder and set up
  a new one; the old tokens should then be revoked too.
