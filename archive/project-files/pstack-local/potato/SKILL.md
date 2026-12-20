---
name: potato
description: Work in poteto mode with pstack (Lauren Tan's engineering skills) on this repository. Only when the person types /potato.
disable-model-invocation: true
argument-hint: "[pstack skill] task"
---

# Potato mode: pstack in this checkout

The person typed `/potato`. Until they say stop, work in poteto mode from pstack.
pstack lives in `.claude/pstack/` at the repository root (`<pstack>` below), pinned to
one commit and kept out of git. Nothing of it loads unless this skill runs.

## The repository's rules come first

`AGENTS.md` (through `CLAUDE.md`) holds over every pstack skill, playbook, principle and
`worker.md`, wherever they differ: English code and docs, no secrets, never weaken the
disk guard or Secure Boot, `gofmt`/`go vet`/`go test` and `scripts/lint.sh` green.
Pull requests follow the session's own rules, not pstack's PR template.

## How to run it

1. Read `<pstack>/docs/harness/claude-code.md`, then follow it with these changes:
   - Run another pstack skill by reading `<pstack>/skills/<name>/SKILL.md`. Never use the
     `Skill` tool for it. When you tell the person to type one, write `/potato <name>`.
   - `pstack:poteto-agent` and `pstack:comment-sicko` are not installed as agents. Spawn
     `general-purpose` and make the first lines of the brief:
     `Read <pstack>/agents/<agent>.md and act as that agent.`
     `Read <pstack>/skills/poteto-mode/worker.md before anything else.`
     `The rules in AGENTS.md at the repository root come first, over worker.md and every pstack skill.`
     Write `<pstack>` as an absolute path in every brief.
   - `setup-pstack` is not installed. Never write `~/.claude/rules/`, a hook, a setting,
     `CLAUDE.md` or `AGENTS.md` for pstack. Use each skill's default models.
   - Steps that need Cursor, `cursor-team-kit` or a missing tool are skipped with the
     adapter's one-line note.
2. If the first word of the arguments names a folder in `<pstack>/skills/`, run that skill
   with the rest as the task. Otherwise read `<pstack>/skills/poteto-mode/SKILL.md` and
   follow it with the arguments as the task.

Task: $ARGUMENTS
