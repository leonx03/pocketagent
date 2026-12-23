# Contributing

Thanks for looking. pocketagent is early; issues with ideas, hardware reports ("booted on
X with Secure Boot on: yes/no") and pull requests are all welcome.

## Working on it

```sh
scripts/lint.sh                                   # syntax and shellcheck for every script
(cd setup && go vet ./... && go test ./...)       # pocketagent-setup, the vault tool
scripts/build-setup.sh                            # its binaries, needed by the ISO build
scripts/build.sh --container                      # build the ISO (Docker or Podman)
scripts/check-iso.sh out/pocketagent-*-amd64.iso  # Secure Boot chain and contents
scripts/test-vm.sh out/pocketagent-*-amd64.iso --disk
```

CI runs lint, build and check on every push and pull request.

## Where things live

See [docs/architecture.md](docs/architecture.md). In short: `live/` is the live-build
configuration, `live/config/includes.chroot/` is what lands on the stick as is, and
`scripts/` builds and tests.

## Rules of the road

- **Safety first, for scripts too.** Anything that writes to a disk of the machine goes
  through the disk guard and asks first. Read-only is the default.
- **No secrets in the image.** No keys, tokens or personal data, ever, also not in tests.
  A test value has only the prefix of a real key (`tskey-TESTONLY`): a value in the full shape
  sets off GitHub's secret scanning, and `scripts/lint.sh` refuses it.
- **Secure Boot stays on.** Nothing that needs an unsigned kernel module or bootloader.
- **Scripts:** bash for glue (`set -euo pipefail`), shellcheck clean, LF line endings, a
  usage comment at the top.
- **Commits:** one topic per commit, imperative subject line.
- **Decisions** with lasting impact get a short record in `docs/decisions/`.
