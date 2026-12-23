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
	"$inc/usr/local/sbin/pa-bootlog"
	"$inc/usr/local/bin/pa-remote-help"
	"$inc/usr/local/sbin/pa-inventory"
	"$inc/usr/local/bin/pa-qr"
	"$inc/usr/local/bin/pa-vault"
	"$inc/usr/local/bin/pa-vpn"
	"$inc/usr/local/bin/pa-layout"
	"$inc/usr/local/bin/pa-model"
	"$inc/usr/local/bin/pa-installers"
	"$inc/etc/profile.d/pocketagent.sh"
	# The hardware workshop (pa-workshop); its Python part is tested below.
	"$inc/usr/local/sbin/pa-workshop"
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

# Example keys in the full shape of a real one: GitHub's secret scanning mails an alert for each,
# also in tests. Prints the place only, never the value.
keys='tskey-[a-z]+-[A-Za-z0-9]+-[A-Za-z0-9]{8,}|sk-ant-[a-z]+[0-9]{2}-[A-Za-z0-9_-]{80,}|gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{80,}'
if found=$(git grep -nIE "$keys" | cut -d: -f1,2); then
	echo "looks like a real key; in a test, use only the prefix, such as tskey-TESTONLY:"
	echo "$found"
	failed=1
fi

if command -v shellcheck >/dev/null; then
	shellcheck --external-sources "${files[@]}" || failed=1
else
	echo "lint.sh: shellcheck not installed; only syntax was checked"
fi

# PowerShell scripts: syntax only. GitHub's Ubuntu runners have pwsh.
if command -v pwsh >/dev/null; then
	# shellcheck disable=SC2016  # PowerShell code, expanded by pwsh, not bash
	pwsh -NoProfile -Command '& {
		$failed = 0
		foreach ($f in $args) {
			$errors = $null
			[void][System.Management.Automation.Language.Parser]::ParseFile((Resolve-Path $f).Path, [ref]$null, [ref]$errors)
			foreach ($e in $errors) { "syntax error: {0}:{1}: {2}" -f $f, $e.Extent.StartLineNumber, $e.Message; $failed = 1 }
		}
		exit $failed
	}' scripts/*.ps1 debloat/*.ps1 debloat/tests/*.ps1 setup/unattend/*.ps1 setup/unattend/tests/*.ps1 || failed=1
else
	echo "lint.sh: pwsh not installed; PowerShell scripts were not checked"
fi

# The link search of the QR sign-in key, with mawk as on the stick when it is here.
bash scripts/test-pa-qr.sh || failed=1
# How pa-model reads the graphics cards, from recorded output.
bash scripts/test-pa-model.sh || failed=1

# The hardware workshop's verdicts and spec comparison, against fake /sys and command output.
python3 -I scripts/test-workshop.py || failed=1

[ "$failed" -eq 0 ] && echo "lint.sh: ok"
exit "$failed"
