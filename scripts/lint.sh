#!/usr/bin/env bash
# Static checks for every script in the repository: syntax, and shellcheck when it is installed.
# CI runs this with shellcheck; run it before you push.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

inc=live/config/includes.chroot
files=(
	scripts/*.sh
	live/auto/*
	live/config/hooks/normal/*.hook.chroot
	"$inc/usr/local/bin/pocketagent"
	"$inc/usr/local/sbin/pa-diskguard"
	"$inc/etc/profile.d/pocketagent.sh"
)

failed=0
for f in "${files[@]}"; do
	case $(head -n1 "$f") in
		*bash*) shell="bash" ;;
		*) shell="sh" ;;
	esac
	if ! "$shell" -n "$f"; then
		echo "syntax error: $f"
		failed=1
	fi
	if grep -q $'\r' "$f"; then
		echo "CRLF line endings: $f"
		failed=1
	fi
done

if command -v shellcheck >/dev/null; then
	shellcheck --external-sources "${files[@]}" || failed=1
else
	echo "lint.sh: shellcheck not installed; only syntax was checked"
fi

[ "$failed" -eq 0 ] && echo "lint.sh: ok"
exit "$failed"
