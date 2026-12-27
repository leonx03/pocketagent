//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"

	"golang.org/x/sys/unix"
)

// wimlibSplit splits a Windows image with wimlib, as Microsoft's DISM does on Windows.
func wimlibSplit(src, dst string) error {
	tool, err := exec.LookPath("wimlib-imagex")
	if err != nil {
		return fmt.Errorf("wimlib-imagex is missing, needed to split install.wim (Debian, Ubuntu: apt install wimtools; macOS: brew install wimlib)")
	}
	c := exec.Command(tool, "split", src, dst, strconv.Itoa(wimPart))
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("wimlib-imagex split: %w", err)
	}
	return nil
}

// isAdmin: making the slots (layout) needs root on Linux; elsewhere layout says itself
// what it can do.
func isAdmin() bool { return runtime.GOOS != "linux" || os.Geteuid() == 0 }

const adminSteps = `  run it again with sudo:  sudo pocketagent-setup installers`

// osVolumeSize is the size of the file system mounted at dir.
func osVolumeSize(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Blocks) * int64(st.Bsize), nil
}
