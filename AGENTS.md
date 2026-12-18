# Notes for coding agents working on this repository

This file is for agents that develop pocketagent. The rules for the agent that runs *on the
stick* are in `live/config/includes.chroot/etc/pocketagent/AGENTS.md`; do not mix them up.

- Read `docs/architecture.md` first; `CONTRIBUTING.md` has the rules of the road.
- The image only builds on Linux (`scripts/build.sh`, or `--container`). On other systems,
  check your work with `scripts/lint.sh` and let CI build.
- Everything under `live/config/includes.chroot/` ships on the stick as is. Executable
  files there need their mode set in `5020-pocketagent-system.hook.chroot`, and new
  scripts belong in the file list of `scripts/lint.sh`.
- A new agent: a line in `agents.list`, and make sure it reads the rules (the table in
  `docs/architecture.md`). `scripts/check-iso.sh` checks every listed agent.
- `setup/` is pocketagent-setup in Go (the vault, decision 0002): `gofmt`, `go vet` and
  `go test` must pass; CI runs them. The image build needs `setup/dist` from
  `scripts/build-setup.sh`.
- Never weaken the disk guard or Secure Boot to make something work. Ask instead.
- Never put keys, tokens or personal data in the repository or the image.
- Docs and code comments are in English.
