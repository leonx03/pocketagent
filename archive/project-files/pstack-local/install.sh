#!/usr/bin/env bash
# Install pstack for /potato in one local checkout, outside git.
#   bash install.sh /path/to/pocketagent
set -euo pipefail
COMMIT=2fe20ae5594afb9531310e2757d2b9b07d931124
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "${1:?usage: install.sh REPO}" && git rev-parse --show-toplevel)
dest="$repo/.claude/pstack"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
git -C "$tmp" init -q src
git -C "$tmp/src" remote add origin https://github.com/cursor/plugins.git
git -C "$tmp/src" sparse-checkout set --no-cone /harness/pstack/claude-code/
git -C "$tmp/src" -c core.autocrlf=false fetch -q --depth 1 --filter=blob:none origin "$COMMIT"
git -C "$tmp/src" -c core.autocrlf=false -c advice.detachedHead=false checkout -q FETCH_HEAD
[ "$(git -C "$tmp/src" rev-parse HEAD)" = "$COMMIT" ]
rm -rf "$dest"; mkdir -p "$dest" "$repo/.claude/skills/potato"
cp -a "$tmp/src/harness/pstack/claude-code/." "$dest/"
rm -rf "$dest/skills/setup-pstack" "$dest/.claude-plugin" "$dest/plugin.json"
for f in "$dest"/skills/*/SKILL.md; do grep -q '^disable-model-invocation: true' "$f" || { echo "can start on its own: $f" >&2; exit 1; }; done
cp "$here/potato/SKILL.md" "$repo/.claude/skills/potato/SKILL.md"
ex="$(git -C "$repo" rev-parse --git-path info/exclude)"; case $ex in /*) ;; *) ex="$repo/$ex";; esac
for p in /.claude/pstack/ /.claude/skills/potato/; do grep -qxF "$p" "$ex" 2>/dev/null || echo "$p" >>"$ex"; done
echo "pstack at $COMMIT in $dest; type /potato in Claude Code"
