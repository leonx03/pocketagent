package main

// The terminal: leave it as we found it working, whatever happens.
//
// A console's input mode outlives the program that set it. On Windows, Ctrl+C at a
// prompt that reads without echo (term.ReadPassword turns off echo and line input), or a
// `claude setup-token` that ends early in raw mode, leaves the window without echo and
// without line input. The next prompt then shows nothing you type and never sees Enter:
// it looks frozen. So pocketagent-setup puts the terminal in a sane mode at start and
// after every child program, restores that mode on Ctrl+C, and lets Ctrl+C during
// `claude setup-token` stop only that program.

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync/atomic"
	"syscall"

	"golang.org/x/term"
)

// Windows console input mode flags (SetConsoleMode); here so the logic is testable anywhere.
const (
	winProcessedInput = 0x0001
	winLineInput      = 0x0002
	winEchoInput      = 0x0004
	winVTInput        = 0x0200
)

// saneWindowsMode: a console that reads whole lines, shows what you type and turns Ctrl+C
// into a signal; no virtual terminal input (arrow keys as escape codes).
func saneWindowsMode(mode uint32) uint32 {
	return (mode | winProcessedInput | winLineInput | winEchoInput) &^ winVTInput
}

var (
	saneState  *term.State // the terminal's mode after saneConsole, to restore
	childAlive atomic.Bool // a child program (claude setup-token) owns the terminal
	interrupts chan os.Signal
)

// setupConsole runs once at start: a sane terminal, and a handler that restores it on
// Ctrl+C before the program ends.
func setupConsole() {
	saneConsole()
	interrupts = make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
	go func() {
		for range interrupts {
			if childAlive.Load() {
				continue // the child gets Ctrl+C too, and ends; we carry on
			}
			restoreConsole()
			fmt.Fprintln(os.Stderr, "\nStopped. Nothing was changed by the step you stopped.")
			os.Exit(130)
		}
	}()
}

// saneConsole repairs the terminal's input mode and remembers it.
func saneConsole() {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return
	}
	makeSane(fd)
	if st, err := term.GetState(fd); err == nil {
		saneState = st
	}
}

func restoreConsole() {
	if saneState != nil {
		_ = term.Restore(int(os.Stdin.Fd()), saneState)
	}
}

// runInteractive runs a program that talks to the person directly. Ctrl+C stops that
// program, not this one, and the terminal is repaired afterwards, however it ended.
func runInteractive(c *exec.Cmd) error {
	childAlive.Store(true)
	defer func() {
		childAlive.Store(false)
		saneConsole()
		stdin.Reset(os.Stdin) // drop anything the child left half read
	}()
	return c.Run()
}
