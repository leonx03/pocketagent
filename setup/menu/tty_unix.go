//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/term"
)

// interact runs the menu on the controlling terminal until the person picks something.
// It draws on /dev/tty, so standard output stays free for the answer.
func interact(m *model) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", fmt.Errorf("no terminal: %w", err)
	}
	defer tty.Close()
	fd := int(tty.Fd())
	w, h, err := term.GetSize(fd)
	if err != nil {
		return "", fmt.Errorf("no terminal size: %w", err)
	}
	if w < minW || h < minH {
		return "", fmt.Errorf("the terminal is %dx%d; the menu needs %dx%d", w, h, minW, minH)
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return "", fmt.Errorf("cannot set up the terminal: %w", err)
	}
	// Alternate screen where there is one, no cursor, a clean screen.
	fmt.Fprint(tty, "\x1b[?1049h\x1b[?25l\x1b[0m\x1b[2J")
	defer func() {
		fmt.Fprint(tty, "\x1b[0m\x1b[2J\x1b[H\x1b[?25h\x1b[?1049l")
		_ = term.Restore(fd, old)
	}()

	bx := boxFor()
	draw := func() {
		w, h, err := term.GetSize(fd)
		if err != nil {
			return
		}
		if w < minW || h < minH {
			fmt.Fprintf(tty, "\x1b[0m\x1b[2J\x1b[HMake the window at least %dx%d.", minW, minH)
			return
		}
		fmt.Fprint(tty, "\x1b[H"+strings.Join(render(m, w, h, bx), "\r\n")+sgrReset)
	}

	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGWINCH, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer signal.Stop(signals)

	input := make(chan []byte)
	go func() {
		defer close(input)
		buf := make([]byte, 256)
		for {
			n, err := tty.Read(buf)
			if n > 0 {
				b := make([]byte, n)
				copy(b, buf[:n])
				input <- b
			}
			if err != nil {
				return
			}
		}
	}()

	draw()
	for {
		select {
		case sig := <-signals:
			if sig != syscall.SIGWINCH {
				return "", errQuit
			}
			draw()
		case b, ok := <-input:
			if !ok {
				return "", errQuit
			}
			for _, k := range decodeKeys(b) {
				id, quit := m.handle(k)
				if quit {
					return "", errQuit
				}
				if id != "" {
					return id, nil
				}
			}
			draw()
		}
	}
}
