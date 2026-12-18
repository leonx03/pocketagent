#!/usr/bin/env bash
# Print the MBR partition table of an image, one line per partition:
#   NUMBER TYPE START SIZE      (type as 0x.., start and size in 512-byte blocks)
#
#   scripts/mbr-partitions.sh IMAGE
#
# Used by build.sh (to find a free slot) and check-iso.sh (to find the POCKETAGENT partition).
set -euo pipefail
img=${1:?usage: scripts/mbr-partitions.sh IMAGE}
# xorriso's report: "MBR partition    :   1   0x80  0x00          64    3424256"
xorriso -indev "$img" -report_system_area plain 2>/dev/null |
	awk '$1 == "MBR" && $2 == "partition" && $3 == ":" { print $4, $6, $7, $8 }'
