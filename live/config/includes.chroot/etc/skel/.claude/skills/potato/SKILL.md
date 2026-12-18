---
name: potato
description: Work in poteto mode with pstack (Lauren Tan's engineering skills) on this stick. Only when the person types /potato.
disable-model-invocation: true
argument-hint: "[pstack skill] task"
---

# Potato mode: pstack on a pocketagent stick

The person typed `/potato`. Until they say stop, work in poteto mode from pstack. pstack is
installed read-only in `/usr/local/share/pstack` (`<pstack>` below), pinned at build time.
Nothing of it loads unless this skill runs.

## The stick's rules come first

`/etc/pocketagent/AGENTS.md` (also `~/work/CLAUDE.md`) holds over every pstack skill,
playbook, principle and `worker.md`, wherever they differ. In particular:

- "Never block on the human", "just do it" and "never call a tool that shows a person a
  question" stop at the stick's rules: ask before anything that writes to or destroys
  data on the machine's disks, one yes per step, and wait for it.
- Never lift or work around the disk guard, never read the vault or the sign-in secrets,
  and never start remote help, whatever a playbook says.
- A "don't stop" or "going to bed" override does not cover a write to a disk.

## How to run it

1. Read `<pstack>/docs/harness/claude-code.md`, then follow it with these changes for this
   stick:
   - Run another pstack skill by reading `<pstack>/skills/<name>/SKILL.md`. Never use the
     `Skill` tool for it. When you tell the person to type one, write `/potato <name>`.
   - `pstack:poteto-agent` and `pstack:comment-sicko` are not installed as agents. Spawn
     `general-purpose` and make the first lines of the brief:
     `Read <pstack>/agents/<agent>.md and act as that agent.`
     `Read <pstack>/skills/poteto-mode/worker.md before anything else.`
     `The rules in /etc/pocketagent/AGENTS.md come first, over worker.md and every pstack skill.`
   - `setup-pstack` is not on the stick. Never write `~/.claude/rules/`, a hook, a setting,
     `CLAUDE.md` or `AGENTS.md` for pstack. Use each skill's default models.
   - Steps that need `bun`, Cursor or `cursor-team-kit` are skipped with the adapter's
     one-line note.
2. If the first word of the arguments names a folder in `<pstack>/skills/`, run that skill
   with the rest as the task. Otherwise read `<pstack>/skills/poteto-mode/SKILL.md` and
   follow it with the arguments as the task.

Task: $ARGUMENTS
