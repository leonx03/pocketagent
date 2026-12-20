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

The Windows build of pocketagent-setup that was in the folder is not in git; build it
with `scripts/build-setup.sh`.
