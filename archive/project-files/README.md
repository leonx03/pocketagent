# Project files archive

Files that lived in the shared project folder while pocketagent was built with Claude,
kept here when that project was closed. None of this ships on the stick or is used by
the build.

- `hardware-checklist.md`: one round of hardware tests on real machines (in Dutch).
  The results belong in `docs/hardware.md`.
- `menu-preview.png`: a preview of the redesigned stick menu.
- `pstack-local/`: an installer that puts pstack (pinned) and a `/potato` skill into a
  local checkout, outside git (`.git/info/exclude`). Run `bash install.sh /path/to/repo`
  or `install.ps1`. The stick variant was dropped (PR 19, closed).

- `repair/pocketagent-setup-windows-amd64.exe`: the Windows build of pocketagent-setup
  from 2026-12-18 (sha256 c15faf34436fa22fb98bbf058c1122ec7107ab5085da45c6add8777172099204).
  A newer one is built by `scripts/build-setup.sh`.
