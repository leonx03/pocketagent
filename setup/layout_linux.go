//go:build linux

package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

const adminHint = " (run it with sudo)"

// findDisk finds the block device under the mount that holds dir, and its parent disk.
func findDisk(dir string) (disk, error) {
	dev, err := mountSource(dir)
	if err != nil {
		return disk{}, err
	}
	name, err := parentDisk(filepath.Base(dev))
	if err != nil {
		return disk{}, err
	}
	sys := "/sys/class/block/" + name
	d := disk{Path: "/dev/" + name, Name: name, Model: readSys(sys + "/device/model")}
	n, err := strconv.ParseInt(readSys(sys+"/size"), 10, 64)
	if err != nil {
		return disk{}, fmt.Errorf("cannot read the size of %s", d.Path)
	}
	d.Size = n * sector
	real, _ := filepath.EvalSymlinks(sys)
	d.Removable = strings.Contains(real, "/usb")
	// A loop device is an image file, not a disk of the machine: scripts/test-layout.sh.
	if strings.HasPrefix(name, "loop") && os.Getenv("POCKETAGENT_TEST_LOOP") == "1" {
		d.Removable = true
	}
	// On the stick itself, only the disk it booted from.
	if live, err := mountSource("/run/live/medium"); err == nil && isMountPoint("/run/live/medium") {
		if ln, err := parentDisk(filepath.Base(live)); err == nil && ln != name {
			return disk{}, fmt.Errorf("the POCKETAGENT drive is on %s, but this system booted from %s: not touching it", name, ln)
		}
		d.Removable = true // the boot disk of the live system is the stick
	}
	return d, nil
}

// isMountPoint: something is mounted at dir itself, not only above it.
func isMountPoint(dir string) bool {
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 4 && unescapeMount(f[4]) == dir {
			return true
		}
	}
	return false
}

func readSys(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

// mountSource returns the device mounted at the longest mount point that holds dir.
func mountSource(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return "", err
	}
	defer f.Close()
	best, src := "", ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// ID PARENT MAJ:MIN ROOT MOUNTPOINT OPTIONS ... - FSTYPE SOURCE SUPEROPTIONS
		fields := strings.Fields(sc.Text())
		sep := -1
		for i, x := range fields {
			if x == "-" {
				sep = i
				break
			}
		}
		if len(fields) < 5 || sep < 0 || sep+2 >= len(fields) {
			continue
		}
		mp := unescapeMount(fields[4])
		if (abs == mp || strings.HasPrefix(abs, strings.TrimSuffix(mp, "/")+"/")) && len(mp) >= len(best) {
			best, src = mp, fields[sep+2]
		}
	}
	if !strings.HasPrefix(src, "/dev/") {
		return "", fmt.Errorf("%s is not on a disk partition", dir)
	}
	return src, nil
}

func unescapeMount(s string) string {
	r := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	return r.Replace(s)
}

// parentDisk returns the disk a partition belongs to (sdb for sdb3); a whole disk returns itself.
func parentDisk(part string) (string, error) {
	sys := "/sys/class/block/" + part
	if _, err := os.Stat(sys); err != nil {
		return "", fmt.Errorf("no block device %s", part)
	}
	if _, err := os.Stat(sys + "/partition"); err != nil {
		return part, nil
	}
	real, err := filepath.EvalSymlinks(sys)
	if err != nil {
		return "", err
	}
	return filepath.Base(filepath.Dir(real)), nil
}

func partPath(d disk, n int) string {
	if r := []rune(d.Path); unicode.IsDigit(r[len(r)-1]) {
		return fmt.Sprintf("%sp%d", d.Path, n)
	}
	return fmt.Sprintf("%s%d", d.Path, n)
}

// applyLayout writes the extended boot records first and sector 0 last, so a write that
// stops halfway leaves the table as it was. Then the kernel learns the new partitions
// (partx, which leaves the mounted ones alone) and they are formatted.
func applyLayout(d disk, p Plan, sec0 []byte) error {
	for _, tool := range []string{"partx", "mkfs.fat", "mkfs.exfat"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s is missing (packages util-linux, dosfstools, exfatprogs)", tool)
		}
	}
	writes := append(p.EBRs(), Write{At: 0, Data: p.Sector0(sec0)})
	if err := writeSectors(d.Path, writes); err != nil {
		return err
	}
	last := 4 + len(p.Parts)
	if err := runTool("partx", "--add", "--nr", fmt.Sprintf("4:%d", last), d.Path); err != nil {
		return fmt.Errorf("the kernel did not pick up the new partitions: %w", err)
	}
	_ = runTool("udevadm", "settle")
	for i, x := range p.Parts {
		dev := partPath(d, 5+i)
		fmt.Printf("Formatting %s as %s (%s)...\n", dev, x.FS, x.Label)
		var err error
		if x.FS == "fat32" {
			err = runTool("mkfs.fat", "-F", "32", "-n", x.Label, dev)
		} else {
			err = runTool("mkfs.exfat", "-L", x.Label, dev)
		}
		if err != nil {
			return fmt.Errorf("formatting %s: %w", dev, err)
		}
	}
	return nil
}

func restoreLayout(d disk, sec0 []byte) error {
	if err := writeSectors(d.Path, []Write{{At: 0, Data: sec0}}); err != nil {
		return err
	}
	if err := runTool("partx", "--add", "--nr", "4:", d.Path); err != nil {
		return fmt.Errorf("the table is back, but the kernel did not pick it up (unplug the stick and plug it in again): %w", err)
	}
	return nil
}

func writeSectors(path string, ws []Write) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_SYNC, 0)
	if err != nil {
		return fmt.Errorf("cannot open %s for writing: %w%s", path, err, adminHint)
	}
	for _, w := range ws {
		if _, err := f.WriteAt(w.Data, w.At); err != nil {
			f.Close()
			return fmt.Errorf("writing %s at %s: %w", path, human(w.At), err)
		}
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func runTool(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return errors.New(name + ": " + err.Error())
	}
	return nil
}

// clearLayout makes the kernel forget the old extended partition and its logical
// partitions, so applyLayout can add the new ones. Nothing on the disk changes here; a
// mounted slot or PA-DATA stops it.
func clearLayout(d disk, _ []byte, old []Part) error {
	mounts, _ := os.ReadFile("/proc/mounts")
	for _, l := range strings.Split(string(mounts), "\n") {
		f := strings.Fields(l)
		for n := 5; n < 5+len(old) && len(f) > 1; n++ {
			if f[0] == partPath(d, n) {
				return fmt.Errorf("%s is mounted at %s: unmount the slots and PA-DATA first (sudo umount %s); nothing was changed", f[0], unescapeMount(f[1]), f[0])
			}
		}
	}
	// It fails when the kernel no longer knows them (a table put back after an image update).
	_ = runTool("partx", "--delete", "--nr", fmt.Sprintf("4:%d", 4+len(old)), d.Path)
	return nil
}
