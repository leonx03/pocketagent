# 0008: A local model on the machine's own graphics card

- Status: proposed (2026-12-18, work package D)
- Date: 2026-12-18

## Context

The agents think in the cloud. A local model lets an agent work without a network, and
keeps what it reads on the machine. The owner's brief (package D, roadmap M5):

- llama.cpp's `llama-server` with the **Vulkan** backend in the image: AMD, Intel and
  NVIDIA (through Mesa's NVK), with Secure Boot on;
- the person picks the model from a list in the menu, with advice from the card's memory:
  fits, tight or too big; without a card the small CPU models are marked;
- models live on the stick's free space ([decision 0003](0003-stick-layout.md):
  `models/` on `PA-DATA`) and are checked against their checksum;
- opencode and Codex are pointed at the local endpoint;
- **not** CUDA and not gpu-unlock (roadmap M5 says why). A CUDA route, if ever, only as an
  opt-in with the owner's own Secure Boot key.

## Decision

### llama.cpp from its own release, pinned

The image carries llama.cpp's **official Linux Vulkan build** (`llama-bNNNN-bin-ubuntu-
vulkan-x64.tar.gz`, from github.com/ggml-org/llama.cpp), pinned to one build with its
SHA-256 in `5050-pocketagent-llama.hook.chroot`, like Node.js in `5000`. It goes to
`/opt/llama.cpp` with links in `/usr/local/bin`. The hook fails the build when a library
it needs is missing from the image.

Today: b12939 (2026-12-03), 34 MB packed. It has `--fit` (sizes context and GPU layers to the
card when it loads), `--list-devices` (what the menu reads) and the OpenAI Responses API
that Codex needs.

### Vulkan through Mesa, nothing out of tree

`libvulkan1` and `mesa-vulkan-drivers` from Debian 13: RADV (AMD), ANV (Intel), NVK
(NVIDIA). All run on Debian's signed kernel with its own modules (`amdgpu`, `i915`/`xe`,
`nouveau`), so the Secure Boot chain is unchanged. `check-iso.sh` fails the build if CUDA
libraries or NVIDIA's kernel module ever land in the image.

**NVIDIA.** NVK needs nouveau with NVIDIA's GSP firmware to clock the card up. Debian 13's
kernel (6.12) uses GSP by default from Ada (RTX 40) on; for Turing (RTX 20) and Ampere
(RTX 30) it is behind `nouveau.config=NvGspRm=1`. Linux 6.17 made it the default for those
too. The image sets it in `/etc/modprobe.d/pocketagent-nouveau.conf`, which also reaches
the initramfs. Without GSP firmware nouveau falls back to the old path; `NvGspRm=0` on the
boot line turns it off for one boot. The firmware comes with the image's non-free firmware
(`check-iso.sh` checks it is there). Blackwell (RTX 50) is not supported by nouveau in 6.12:
those cards fall back to the CPU until the kernel is newer.

### The catalog: a short list, pinned

`setup/models.list`, built into `pocketagent-setup`, lists each model with its file, size,
SHA-256, Hugging Face repository, the **commit** it is pinned to, license and kind (`cpu`,
`moe`, `dense`). Downloads come from `https://huggingface.co/REPO/resolve/COMMIT/FILE`, so
the file cannot change under its checksum. The first list (checked 2026-12-18), all Apache
2.0, all llama.cpp's own conversions (ggml-org):

| Model | File | For |
| --- | --- | --- |
| Qwen3.5 4B, Q4_K_M | 3.0 GB | no card, or a small one |
| Gemma 4 12B, Q4_0 | 7.2 GB | 10 to 12 GB cards |
| gpt-oss 20B, MXFP4 | 12.1 GB | 16 GB cards; good with tools |
| Qwen3.8 27B, Q4_K_M | 19.4 GB | 24 GB cards; strongest for code |
| Qwen3.6 35B-A3B, Q4_K_M | 20.5 GB | 24 GB, or partly on the CPU (mixture of experts) |

CI (`scripts/check-models.sh`) compares every line with Hugging Face's metadata: file,
size, SHA-256, license, not gated. Changing the list is editing one file.

### Download and check: `pocketagent-setup models`

The same Go tool as the vault and the layout, so it runs at home (Windows, macOS, Linux)
and on the stick:

- `models` lists the catalog, what is on `PA-DATA`, and advice when given the card's memory;
- `models get ID` downloads to `models/FILE.part`, resumes a stopped download, and keeps
  the file only if its SHA-256 matches; it writes `FILE.sha256` (for a check by hand);
- `models verify ID` reads the file again. A passed check is recorded in `FILE.verified`
  with size and modification time, so an unchanged file is not read again at every load,
  and a file copied by hand is checked before its first load.

At home the tool finds `PA-DATA` by its label.

### The advice

From the card's memory as llama.cpp's Vulkan backend reports it (`llama-server
--list-devices`, which is also what it will use) and the machine's RAM:

| Advice | When | Context |
| --- | --- | --- |
| fits | file + 3 GB ≤ card | 32K |
| tight | file + 1.75 GB ≤ card | 16K |
| partly | the rest fits in RAM (3 GB kept back) | 16K, part of it on the CPU |
| too big | not even with RAM | not offered |
| CPU ok / slow | no card: `cpu` models are fine, others slow | 16K |

Integrated graphics count as shared memory: card and RAM are not added up. The margins
are on the safe side; `--fit` does the exact sum at load time, so an estimate that is off
costs speed, not a crash. With more than one card the advice is for the biggest discrete
one.

### The server: local only

`pocketagent-llama.service`, not enabled at boot. `pa-model` writes the model and context
to `/run/pocketagent/llama.env` and starts it. It runs as the user `agent` (with the
`render` group, for the card) and listens on **127.0.0.1:8080 only**, with `--offline` and
no web UI, under systemd's sandboxing (`ProtectSystem=strict`, `NoNewPrivileges`). The
model is served under the name `local`, so the agents' configs never change.

### The agents

The image's `/etc/skel` gives both agents a provider for `http://127.0.0.1:8080/v1`; their
defaults stay on the online providers.

- **Codex**: `[model_providers.pocketagent-local]` with `wire_api = "responses"` in
  `~/.codex/config.toml` (Codex dropped Chat Completions in February 2026), and the profile
  `local` in `~/.codex/local.config.toml` (Codex's current profile format). Started as
  `codex --profile local`.
- **opencode**: an `@ai-sdk/openai-compatible` provider `pocketagent-local` (bundled in
  opencode, nothing to download). Started as `opencode --model pocketagent-local/local`,
  with `OPENCODE_DISABLE_MODELS_FETCH=1` so it does not wait for models.dev offline.

While a model is loaded, the menu offers "opencode, with the local model" and "Codex CLI,
with the local model". Claude Code and Gemini CLI are not pointed at it.

## Alternatives considered

| Alternative | Why not |
| --- | --- |
| **CUDA** (NVIDIA's driver) | Its kernel module is not signed by Debian: Secure Boot off, or the owner's key (MOK) enrolled on every machine. Out by the brief. |
| **gpu-unlock** | Needs the CUDA route, barely helps quantized GGUF (roadmap M5). Out by the brief. |
| **Debian's llama.cpp package** | `llama.cpp` is in Debian testing, `ggml` with `libggml1-backend-vulkan` in trixie-backports; signed by Debian, which is better. Not chosen yet: on 2026-12-18 it could not be confirmed that `llama.cpp` itself (not only `ggml`) is in trixie-backports, and backports trail upstream by weeks. Worth switching to once confirmed: a package list change, and the hook goes. |
| **Building llama.cpp in the image build** | Needs a compiler, Vulkan headers and shader tools in the chroot and adds many minutes to every build, for the same binary. |
| **Ollama** | One more daemon and model store with its own format; llama-server is what Ollama and LM Studio wrap, and the agents speak to it directly. |
| **Models in the image** | The image is held under 2 GiB (decision 0003); models are 3 to 20 GB. |
| **Download at every boot** | Slow, and no network is exactly when a local model helps. Kept on `PA-DATA` instead. |
| **Any model from Hugging Face by name** | No checksum to check against, and no advice. The catalog is short on purpose; adding a line is easy. |

## Consequences

- The image grows by about 100 MB unpacked (llama.cpp) plus the Vulkan drivers.
- llama.cpp is updated by hand, like Node.js: a new build number and checksum in the hook.
- The catalog ages: models get better every few months. `check-models.sh` keeps the lines
  honest, not current; refresh it when a release is cut.
- A model needs a stick with the layout of decision 0003.
- NVIDIA support is as good as NVK and nouveau in Debian 13. A newer Mesa or kernel (from
  trixie-backports) is the lever if NVK turns out too slow on the owner's RTX card.

## To verify on real hardware

On the owner's PC with the RTX card, Secure Boot on:

1. "Local model" shows the card and its memory; the advice makes sense for it.
2. A model that fits loads; `pa-model status` shows how many layers went to the GPU.
3. Without network, "opencode, with the local model" answers a question.
4. Speed: tokens per second in llama-server's log, for `docs/hardware.md`.
5. Later: an AMD card, Intel graphics, and a machine without a card (the 4B on the CPU).
