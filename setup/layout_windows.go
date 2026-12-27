//go:build windows

package main

import (
	"errors"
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

// applyLayout hands the plan to diskpart, which partitions and formats. diskpart writes
// the partition table anew and leaves out the image's slot 1 (see UnshuffleSlots), so
// afterwards sector 0 gets the image's slots back from before, with diskpart's extended
// partition in slot 4.
func applyLayout(d disk, p Plan, sec0 []byte) error {
	if err := diskpart(p.DiskpartScript(d.Number)); err != nil {
		return err
	}
	// Only sector 0 is needed here; whether the stick checks out is for checked() after.
	after, _, err := readSector0(d.Path)
	if after == nil {
		return fmt.Errorf("diskpart ran, but sector 0 cannot be read back: %w", err)
	}
	ext, ok := ExtendedAt(after)
	if !ok {
		return errors.New("diskpart ran, but the partition table has no extended partition at 8 GiB")
	}
	return restoreLayout(d, SetSlot4(sec0, ext))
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

// clearLayout empties MBR slot 4, so Windows lets go of the old logical partitions and
// diskpart sees free space after the image zone. Only sector 0 is written; the image's
// slots in it stay as they are.
func clearLayout(d disk, sec0 []byte, _ []Part) error {
	return restoreLayout(d, SetSlot4(sec0, entry{}))
}
