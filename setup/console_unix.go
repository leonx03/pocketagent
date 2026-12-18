//go:build !windows

package main

import "golang.org/x/sys/unix"

// makeSane turns echo, line editing and Ctrl+C back on, as `stty sane` would for these.
func makeSane(fd int) {
	t, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return
	}
	want := *t
	want.Lflag |= unix.ECHO | unix.ICANON | unix.ISIG
	want.Iflag |= unix.ICRNL
	if want != *t {
		_ = unix.IoctlSetTermios(fd, ioctlSetTermios, &want)
	}
}
