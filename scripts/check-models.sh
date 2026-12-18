#!/usr/bin/env bash
# Check the local model catalog (setup/models.list, decision 0008) against Hugging Face: each
# file exists at its pinned revision, with the size and SHA-256 the catalog says, under the
# license it says. Reads metadata only; downloads no model.
#
#   scripts/check-models.sh     CI runs this; needs curl, python3 and access to huggingface.co
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
API=https://huggingface.co/api/models
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failed=0

get() { # URL FILE
	curl -fsS --retry 3 --retry-delay 5 --max-time 60 -o "$2" "$1"
}

while IFS='|' read -r id file sha bytes repo rev license _ _; do
	case $id in '' | \#*) continue ;; esac
	if ! get "$API/$repo/tree/$rev" "$tmp/tree.json" || ! get "$API/$repo/revision/$rev" "$tmp/info.json"; then
		echo "FAIL  $id: $repo at $rev not found on Hugging Face"
		failed=1
		continue
	fi
	if python3 -I - "$tmp/tree.json" "$tmp/info.json" "$file" "$sha" "$bytes" "$license" <<'PY'; then
import json, sys
tree, info, name, sha, size, lic = sys.argv[1:]
entry = next((e for e in json.load(open(tree)) if e.get("path") == name), None)
problems = []
if entry is None:
    problems.append(f"{name} is not in the repository at that revision")
else:
    if entry.get("size") != int(size):
        problems.append(f"size {entry.get('size')}, catalog says {size}")
    if (entry.get("lfs") or {}).get("oid") != sha:
        problems.append(f"sha256 {(entry.get('lfs') or {}).get('oid')}, catalog says {sha}")
meta = json.load(open(info))
if meta.get("gated"):
    problems.append("the repository is gated: a download needs an account")
card = (meta.get("cardData") or {}).get("license")
if card != lic:
    problems.append(f"license {card}, catalog says {lic}")
for p in problems:
    print("      " + p)
sys.exit(1 if problems else 0)
PY
		echo "ok    $id: $repo/$file"
	else
		echo "FAIL  $id: $repo/$file"
		failed=1
	fi
done <"$ROOT/setup/models.list"

[ "$failed" -eq 0 ] && echo "check-models.sh: the catalog matches Hugging Face"
exit "$failed"
