//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// darwinVolumes: macOS mounts every FAT32 and exFAT partition of a stick under /Volumes
// by its label. A partition counts only if it is on the same disk as the POCKETAGENT drive.
type darwinVolumes struct{ disk string }

func openVolumes(stick string) (volumes, error) {
	d, removable, err := diskutilInfo(stick)
	if err != nil {
		return nil, err
	}
	if !removable {
		return nil, errors.New("the POCKETAGENT drive is not on a removable or external disk: not touching it")
	}
	return darwinVolumes{disk: d}, nil
}

func (v darwinVolumes) Find(label string) (string, error) {
	dir := filepath.Join("/Volumes", label)
	if _, err := os.Stat(dir); err != nil {
		return "", errNoVolume
	}
	d, _, err := diskutilInfo(dir)
	if err != nil {
		return "", err
	}
	if d != v.disk {
		return "", fmt.Errorf("%s is on %s, not on the stick (%s): not touching it", dir, d, v.disk)
	}
	return dir, nil
}

func (darwinVolumes) Close() {}

// diskutilInfo returns the whole disk under a mounted folder, and whether it is
// removable or external.
func diskutilInfo(dir string) (string, bool, error) {
	out, err := exec.Command("diskutil", "info", "-plist", dir).Output()
	if err != nil {
		return "", false, fmt.Errorf("diskutil info %s: %w", dir, err)
	}
	disk := plistValue(string(out), "ParentWholeDisk")
	if disk == "" {
		return "", false, fmt.Errorf("diskutil does not say which disk holds %s", dir)
	}
	removable := plistValue(string(out), "RemovableMediaOrExternalDevice") == "true" ||
		plistValue(string(out), "Internal") == "false"
	return disk, removable, nil
}

// plistValue reads <key>K</key><string>V</string> or <key>K</key><true/> from a plist.
func plistValue(plist, key string) string {
	m := regexp.MustCompile(`<key>` + regexp.QuoteMeta(key) + `</key>\s*(?:<string>([^<]*)</string>|<(true|false)/>)`).FindStringSubmatch(plist)
	if m == nil {
		return ""
	}
	if m[1] != "" {
		return m[1]
	}
	return m[2]
}

func osMountISO(iso string) (string, func(), error) {
	out, err := exec.Command("hdiutil", "attach", "-readonly", "-nobrowse", "-noverify", iso).Output()
	if err != nil {
		return "", nil, fmt.Errorf("hdiutil attach %s: %w", iso, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if i := strings.Index(line, "/Volumes/"); i >= 0 {
			dir := strings.TrimSpace(line[i:])
			return dir, func() { _ = exec.Command("hdiutil", "detach", dir).Run() }, nil
		}
	}
	return "", nil, fmt.Errorf("hdiutil attached %s but mounted nothing", iso)
}

func splitWIM(src, dst string) error { return wimlibSplit(src, dst) }
