//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const adminHint = " (run pocketagent-setup as administrator: right-click, Run as administrator)"

// findDisk asks Windows which disk holds the drive letter of dir.
func findDisk(dir string) (disk, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return disk{}, err
	}
	vol := strings.TrimSuffix(filepath.VolumeName(abs), ":")
	if len(vol) != 1 {
		return disk{}, fmt.Errorf("%s has no drive letter", dir)
	}
	ps := fmt.Sprintf(`$d = Get-Disk -Number (Get-Partition -DriveLetter %s).DiskNumber; `+
		`"$($d.Number)|$($d.Size)|$($d.BusType)|$($d.IsBoot)|$($d.IsSystem)|$($d.FriendlyName)"`, vol)
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps).Output()
	if err != nil {
		return disk{}, fmt.Errorf("cannot ask Windows which disk drive %s: is on: %w", vol, err)
	}
	f := strings.SplitN(strings.TrimSpace(string(out)), "|", 6)
	if len(f) != 6 {
		return disk{}, fmt.Errorf("unexpected answer from Windows about drive %s: %q", vol, out)
	}
	n, err1 := strconv.Atoi(f[0])
	size, err2 := strconv.ParseInt(f[1], 10, 64)
	if err1 != nil || err2 != nil {
		return disk{}, fmt.Errorf("unexpected answer from Windows about drive %s: %q", vol, out)
	}
	name := "PhysicalDrive" + f[0]
	return disk{
		Path:      `\\.\` + name,
		Name:      name,
		Model:     f[5],
		Size:      size,
		Number:    n,
		Removable: strings.EqualFold(f[2], "USB") && f[3] == "False" && f[4] == "False",
	}, nil
}

// applyLayout hands the plan to diskpart, which partitions and formats.
func applyLayout(d disk, p Plan, _ []byte) error {
	return diskpart(p.DiskpartScript(d.Number))
}

// restoreLayout writes sector 0 (no volume lives there, so Windows allows it to an
// administrator) and lets Windows read the table again.
func restoreLayout(d disk, sec0 []byte) error {
	f, err := os.OpenFile(d.Path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("cannot open %s for writing: %w%s", d.Path, err, adminHint)
	}
	if _, err := f.WriteAt(sec0, 0); err != nil {
		f.Close()
		return fmt.Errorf("writing sector 0: %w", err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return diskpart("rescan\n")
}

func diskpart(script string) error {
	tmp, err := os.CreateTemp("", "pocketagent-layout-*.txt")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(script); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	c := exec.Command("diskpart", "/s", tmp.Name())
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("diskpart: %w%s", err, adminHint)
	}
	return nil
}
