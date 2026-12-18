#!/usr/bin/env bash
# Test how pa-model reads the graphics cards (decision 0008), with recorded output of
# llama-server --list-devices and vulkaninfo --summary instead of real cards.
#
#   scripts/test-pa-model.sh     run by scripts/lint.sh
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
PA_MODEL=$ROOT/live/config/includes.chroot/usr/local/bin/pa-model
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failed=0

# fake NAME OUTPUT: a command that prints OUTPUT.
fake() {
	printf '%s\n' "$2" >"$tmp/$1.out"
	printf '#!/bin/sh\ncat "%s"\n' "$tmp/$1.out" >"$tmp/$1"
	chmod +x "$tmp/$1"
}

vk_device() { # TYPE NAME
	printf 'GPU%s:\n\tapiVersion         = 1.4.318\n\tdeviceType         = PHYSICAL_DEVICE_TYPE_%s\n\tdeviceName         = %s\n\tdriverName         = x\n' "$RANDOM" "$1" "$2"
}

# check NAME WANT: pa-model gpus and best_gpu (the first line it would advise for).
check() {
	local name=$1 want=$2 got
	got=$(PA_MODEL_LLAMA="$tmp/llama" PA_MODEL_VULKANINFO="$tmp/vulkaninfo" bash "$PA_MODEL" gpus)
	if [ "$got" = "$want" ]; then
		echo "ok    $name"
	else
		echo "FAIL  $name"
		echo "      got:  $(printf '%q' "$got")"
		echo "      want: $(printf '%q' "$want")"
		failed=1
	fi
}

# A desktop: an NVIDIA card through NVK and the CPU's own Intel graphics.
fake llama "Available devices:
  Vulkan0: NVIDIA GeForce RTX 3080 (NVK GA102) (10240 MiB, 9800 MiB free)
  Vulkan1: Intel(R) UHD Graphics 770 (ADL-S GT1) (15872 MiB, 15000 MiB free)"
fake vulkaninfo "Devices:
========
$(vk_device DISCRETE_GPU 'NVIDIA GeForce RTX 3080 (NVK GA102)')
$(vk_device INTEGRATED_GPU 'Intel(R) UHD Graphics 770 (ADL-S GT1)')
$(vk_device CPU 'llvmpipe (LLVM 19.1.7, 256 bits)')"
check "discrete and integrated" "NVIDIA GeForce RTX 3080 (NVK GA102)	10240	discrete
Intel(R) UHD Graphics 770 (ADL-S GT1)	15872	integrated"

# A laptop with only integrated graphics.
fake llama "Available devices:
  Vulkan0: AMD Radeon Graphics (RADV REMBRANDT) (8192 MiB, 8000 MiB free)"
fake vulkaninfo "$(vk_device INTEGRATED_GPU 'AMD Radeon Graphics (RADV REMBRANDT)')"
check "integrated only" "AMD Radeon Graphics (RADV REMBRANDT)	8192	integrated"

# No card: llama.cpp lists none.
fake llama "Available devices:
  (none)"
fake vulkaninfo "$(vk_device CPU 'llvmpipe (LLVM 19.1.7, 256 bits)')"
check "no card" ""

# vulkaninfo missing: a listed device counts as discrete.
fake llama "Available devices:
  Vulkan0: AMD Radeon RX 7800 XT (RADV NAVI32) (16368 MiB, 16000 MiB free)"
rm -f "$tmp/vulkaninfo"
check "without vulkaninfo" "AMD Radeon RX 7800 XT (RADV NAVI32)	16368	discrete"

# llama-server that fails or hangs is no card, not an error.
printf '#!/bin/sh\nexit 1\n' >"$tmp/llama"
check "llama-server fails" ""

[ "$failed" -eq 0 ] && echo "test-pa-model.sh: ok"
exit "$failed"
