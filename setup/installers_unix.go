//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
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
