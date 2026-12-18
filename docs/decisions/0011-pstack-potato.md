# 0011: pstack on the stick, only through /potato

- Status: proposed
- Date: 2026-12-18

## Context

The owner wants pstack on the stick: Lauren Tan's ("poteto") skills for rigorous agent
work, MIT, published in [cursor/plugins](https://github.com/cursor/plugins/tree/main/pstack).
Its entry point is `/poteto-mode`, with 22 playbooks, 23 principles, review skills and two
subagents. The owner's condition: nothing of it may fire unless they ask for it with one
skill ("potato mode"). No hook, no skill the model loads by itself, no change to the rules
files, no service and no default.

What could fire on its own, in the Claude Code copy (`harness/pstack/claude-code`,
version 0.15.51):

- 59 of its 60 skills already carry `disable-model-invocation: true`. `setup-pstack` does
  not, and it writes `~/.claude/rules/pstack-models.md`, which Claude Code loads into every
  session.
- The two subagents (`poteto-agent`, `comment-sicko`) would be offered to the model in
  every session if they were installed as agents.
- It has no hooks. The Cursor automations are not in the Claude Code copy.
- opencode also reads `~/.claude/skills` and does not know `disable-model-invocation`.

pstack's own stance clashes with the stick's rules: "never block on the human", "just do
it", and a worker that never asks a question. On the stick every write to a disk waits for
the person's yes.

## Decision

- `5060-pocketagent-pstack.hook.chroot` fetches `harness/pstack/claude-code` from
  cursor/plugins at one pinned commit and checks a SHA-256 over its files, like Node.js
  and llama.cpp. It goes to `/usr/local/share/pstack`, read-only, where no agent looks
  for skills. The hook drops `setup-pstack` and the plugin manifest, and fails the build
  if any skill left could be called by the model on its own.
- One skill, `~/.claude/skills/potato/SKILL.md` (from `/etc/skel`), with
  `disable-model-invocation: true`. `/potato TASK` reads poteto-mode from
  `/usr/local/share/pstack`; `/potato <skill> TASK` runs one pstack skill. It puts the
  stick's `AGENTS.md` above every pstack rule, spawns the subagents as `general-purpose`
  with their file as the brief, and never writes rules, hooks or settings.
- opencode's config in `/etc/skel` denies the skill `potato`, so opencode does not offer it.
  Codex and Gemini CLI do not read `~/.claude/skills`.
- `check-iso.sh` checks all of this in the built image.

Claude Code only. The rules files, the menu and the boot files are unchanged.

## Consequences

- To update pstack: a new commit and checksum in the hook. The hook's comment says how.
- Steps that need `bun`, Cursor or the `cursor-team-kit` plugin are skipped with one line;
  the stick has none of them.
- Without `setup-pstack` every role runs on the skill's default model.
