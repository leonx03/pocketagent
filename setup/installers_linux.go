//go:build linux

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

// linuxVolumes finds the stick's partitions with lsblk. As root (on the stick, through
// pa-installers) it mounts them itself; as a normal user it asks udisks, as a file
// manager would.
type linuxVolumes struct {
	disk    string
	mounted []string
}

func openVolumes(stick string) (volumes, error) {
	d, err := findDisk(stick)
	if err != nil {
		return nil, err
	}
	if !d.Removable {
		return nil, errors.New("the POCKETAGENT drive is not on a removable USB disk: not touching it")
	}
	return &linuxVolumes{disk: d.Path}, nil
}

func (v *linuxVolumes) Find(label string) (string, error) {
	out, err := exec.Command("lsblk", "-rno", "PATH,LABEL,FSTYPE,MOUNTPOINT", v.disk).Output()
	if err != nil {
		return "", fmt.Errorf("lsblk %s: %w", v.disk, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, " ")
		if len(f) < 3 {
			continue
		}
		if f[1] == "" && f[0] != v.disk {
			// lsblk reads labels from udev; without it (a container), ask blkid.
			f[1], f[2] = blkidLabel(f[0])
		}
		if lsblkUnescape(f[1]) != label {
			continue
		}
		dev, fstype := f[0], f[2]
		if len(f) > 3 && f[3] != "" {
			return lsblkUnescape(f[3]), nil
		}
		if fstype != "vfat" && fstype != "exfat" {
			return "", fmt.Errorf("%s (%s) is %q, not FAT32 or exFAT", label, dev, fstype)
		}
		return v.mount(dev, label, fstype)
	}
	return "", errNoVolume
}

func (v *linuxVolumes) mount(dev, label, fstype string) (string, error) {
	if os.Geteuid() != 0 {
		out, err := exec.Command("udisksctl", "mount", "-b", dev, "--no-user-interaction").CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("cannot mount %s (%s): %s%s", label, dev, strings.TrimSpace(string(out)), adminHint)
		}
		m := regexp.MustCompile(` at (.+?)\.?\s*$`).FindStringSubmatch(strings.TrimSpace(string(out)))
		if m == nil {
			return "", fmt.Errorf("udisksctl mounted %s, but where? %q", dev, out)
		}
		return m[1], nil
	}
	dir := filepath.Join("/run/pocketagent/volumes", label)
	if label == "PA-DATA" {
		dir = "/run/pocketagent/data" // where the local models (work package D) mount it too
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	uid, gid := os.Getenv("SUDO_UID"), os.Getenv("SUDO_GID")
	if uid == "" || gid == "" {
		uid, gid = "0", "0"
	}
	opts := "uid=" + uid + ",gid=" + gid + ",fmask=0022,dmask=0022,noexec,nosuid,nodev"
	if out, err := exec.Command("mount", "-t", fstype, "-o", opts, dev, dir).CombinedOutput(); err != nil {
		return "", fmt.Errorf("mount %s: %s", dev, strings.TrimSpace(string(out)))
	}
	v.mounted = append(v.mounted, dir)
	return dir, nil
}

func (v *linuxVolumes) Close() {
	for i := len(v.mounted) - 1; i >= 0; i-- {
		_ = exec.Command("umount", v.mounted[i]).Run()
	}
	v.mounted = nil
}

// blkidLabel reads a partition's label and type straight from the partition.
func blkidLabel(dev string) (label, fstype string) {
	out, _ := exec.Command("blkid", "-p", "-o", "export", dev).Output()
	for _, l := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(l, "LABEL="); ok {
			label = strings.ReplaceAll(v, " ", `\x20`)
		}
		if v, ok := strings.CutPrefix(l, "TYPE="); ok {
			fstype = v
		}
	}
	return label, fstype
}

// lsblk -r writes spaces and other odd characters as \xHH.
func lsblkUnescape(s string) string {
	return regexp.MustCompile(`\\x([0-9a-fA-F]{2})`).ReplaceAllStringFunc(s, func(h string) string {
		var b byte
		fmt.Sscanf(h[2:], "%02x", &b)
		return string([]byte{b})
	})
}

// mountISO mounts an ISO read-only: with mount as root, else with udisks.
func osMountISO(iso string) (string, func(), error) {
	if os.Geteuid() == 0 {
		if err := os.MkdirAll("/run/pocketagent", 0o755); err != nil {
			return "", nil, err
		}
		dir, err := os.MkdirTemp("/run/pocketagent", "iso-")
		if err != nil {
			return "", nil, err
		}
		if out, err := exec.Command("mount", "-o", "loop,ro", iso, dir).CombinedOutput(); err != nil {
			os.Remove(dir)
			return "", nil, fmt.Errorf("mount %s: %s", iso, strings.TrimSpace(string(out)))
		}
		return dir, func() { _ = exec.Command("umount", dir).Run(); os.Remove(dir) }, nil
	}
	out, err := exec.Command("udisksctl", "loop-setup", "-r", "-f", iso, "--no-user-interaction").CombinedOutput()
	if err != nil {
		return "", nil, fmt.Errorf("udisksctl loop-setup: %s%s", strings.TrimSpace(string(out)), adminHint)
	}
	loop := regexp.MustCompile(`/dev/loop[0-9]+`).FindString(string(out))
	if loop == "" {
		return "", nil, fmt.Errorf("udisksctl loop-setup: unexpected answer %q", out)
	}
	drop := func() { _ = exec.Command("udisksctl", "loop-delete", "-b", loop, "--no-user-interaction").Run() }
	out, err = exec.Command("udisksctl", "mount", "-b", loop, "--no-user-interaction").CombinedOutput()
	m := regexp.MustCompile(` at (.+?)\.?\s*$`).FindStringSubmatch(strings.TrimSpace(string(out)))
	if err != nil || m == nil {
		drop()
		return "", nil, fmt.Errorf("udisksctl mount %s: %s", loop, strings.TrimSpace(string(out)))
	}
	return m[1], func() {
		_ = exec.Command("udisksctl", "unmount", "-b", loop, "--no-user-interaction").Run()
		drop()
	}, nil
}

func splitWIM(src, dst string) error { return wimlibSplit(src, dst) }
