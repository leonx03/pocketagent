package main

import "golang.org/x/sys/windows"

func makeSane(fd int) {
	h := windows.Handle(fd)
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return
	}
	if sane := saneWindowsMode(mode); sane != mode {
		_ = windows.SetConsoleMode(h, sane)
	}
}
