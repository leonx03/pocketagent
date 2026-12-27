//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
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
