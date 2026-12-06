#!/usr/bin/env bash
# Tests for the link search of pa-qr (the QR sign-in key), on made-up pane text.
# Runs with every awk it finds: the stick has Debian's default, mawk. lint.sh runs it.
#
#   scripts/test-pa-qr.sh
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

PAQR=live/config/includes.chroot/usr/local/bin/pa-qr
esc=$'\e'
st="$esc\\"
# Shaped like Claude Code's sign-in link (426 characters); every value is made up.
URL='https://claude.ai/oauth/authorize?code=true&client_id=00000000-1111-2222-3333-444444444444&response_type=code&redirect_uri=https%3A%2F%2Fplatform.claude.com%2Foauth%2Fcode%2Fcallback&scope=org%3Acreate_api_key+user%3Aprofile+user%3Ainference+user%3Asessions%3Aclaude_code+user%3Amcp_servers&code_challenge=AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_AbCdE&code_challenge_method=S256&state=ZyXwVuTsRqPoNmLkJiHgFeDcBa9876543210_-ZyXwV'
# Shaped like Gemini CLI's sign-in link; made up as well.
GEMINI='https://accounts.google.com/o/oauth2/v2/auth?redirect_uri=https%3A%2F%2Fcodeassist.google.com%2Fauthcode&access_type=offline&scope=https%3A%2F%2Fwww.googleapis.com%2Fauth%2Fcloud-platform&code_challenge_method=S256&code_challenge=Qq1Ww2Ee3Rr4Tt5Yy6Uu7Ii8Oo9Pp0Aa1Ss2Dd3Ff4G&prompt=consent&state=0123abcd&response_type=code&client_id=000000000000-abcdefghijklmnopqrstuvwxyz012345.apps.googleusercontent.com'

failed=0
count=0

# check NAME WIDTH EXPECTED, with the pane text on stdin
check() {
	local got
	got=$(bash "$PAQR" --find "$2")
	count=$((count + 1))
	if [ "$got" != "$3" ]; then
		printf 'FAIL  %s, with %s\n  want: %s\n  got:  %s\n' "$1" "$awk_name" "$3" "$got"
		failed=1
	fi
}

# Print $1 in lines of $2 characters, each after the prefix $3: a link the agent cut itself.
cut_lines() {
	local u=$1
	while [ -n "$u" ]; do
		printf '%s%s\n' "$3" "${u:0:$2}"
		u=${u:$2}
	done
}

# The same, with each line a hyperlink (OSC 8) to the whole of $1.
osc_lines() {
	local u=$1
	while [ -n "$u" ]; do
		printf ' %s]8;id=x;%s%s%s%s]8;;%s\n' "$esc" "$1" "$st" "${u:0:$2}" "$esc" "$st"
		u=${u:$2}
	done
}

cases() {
	check "one line (tmux joined what the terminal wrapped)" 120 "$URL" <<-EOF
		 Browser didn't open? Use the URL below to sign in (c to copy)

		 $URL

		 Paste code here if prompted >
	EOF
	check "cut by the agent at 100 columns" 100 "$URL" <<-EOF
		 Browser didn't open? Use the URL below to sign in (c to copy)

		$(cut_lines "$URL" 98 " ")

		 Paste code here if prompted >
	EOF
	check "cut at 80 columns, trailing spaces" 80 "$URL" < <(cut_lines "$URL" 77 " " | sed 's/$/  /')
	check "hyperlink on the first line only" 80 "$URL" <<-EOF
		 ${esc}]8;id=91zb5q;${URL}${st}${esc}[38;5;246m${URL:0:77}${esc}[39m${esc}]8;;${st}
		$(cut_lines "${URL:77}" 77 " ")

		 Paste code here if prompted >
	EOF
	check "hyperlink on every line" 64 "$URL" < <(osc_lines "$URL" 60)
	check "colours around a cut link" 80 "$URL" <<-EOF
		 ${esc}[38;5;246m${URL:0:78}${esc}[39m
		$(cut_lines "${URL:78}" 78 " ")
	EOF
	check "UTF-8 before a cut link" 60 "$URL" <<-EOF
		⏺ → ${URL:0:56}
		$(cut_lines "${URL:56}" 58 "  ")
	EOF
	check "the last link wins (device code)" 120 "https://auth.openai.com/codex/device" <<-EOF
		See https://example.com/docs for help.
		  1. Open this link in your browser and sign in to your account
		     https://auth.openai.com/codex/device
		  2. Enter this one-time code (expires in 15 minutes)
		     ABCD-12345
	EOF
	check "a code below a short link is not joined" 120 "https://github.com/login/device" <<-EOF
		Open https://github.com/login/device
		Enter code: 1A2B-3C4D
	EOF
	check "full stop after a link" 120 "https://example.com/a/b" <<<"Read https://example.com/a/b."
	check "link in a box" 40 "https://x.example/abc" <<-EOF
		│ Open https://x.example/abc         │
		│ nextline                           │
	EOF
	check "a long link with a code prompt (Gemini CLI)" 100 "$GEMINI" <<-EOF
		Please visit the following URL to authorize the application:

		$GEMINI

		Enter the authorization code:
	EOF
	check "no link" 80 "" <<-EOF
		Welcome to Claude Code
		Select login method:
	EOF
}

shim=$(mktemp -d)
trap 'rm -rf "$shim"' EXIT
tested=()
for awk_name in mawk gawk; do
	command -v "$awk_name" >/dev/null || continue
	printf '#!/bin/sh\nexec %s "$@"\n' "$awk_name" >"$shim/awk"
	chmod +x "$shim/awk"
	PATH="$shim:$PATH" cases
	tested+=("$awk_name")
done
if [ "${#tested[@]}" -eq 0 ]; then
	awk_name="awk"
	cases
	tested=(awk)
fi

if [ "$failed" -ne 0 ]; then
	echo "test-pa-qr.sh: some checks failed" >&2
	exit 1
fi
echo "test-pa-qr.sh: $count checks passed (${tested[*]})"
