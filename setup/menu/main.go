// pa-menu draws pocketagent's start menu on the stick: a status bar, the menu on the left
// and a pane with the selected item's details and actions on the right. It only draws and
// lets the person choose; the pocketagent script describes the menu and runs the choice.
//
//	pa-menu SPEC          show the menu in SPEC (a file, or - for standard input) on the
//	                      terminal and print the chosen id on standard output
//	pa-menu --dump WxH SPEC
//	                      print the screen once at that size, for tests and docs
//	pa-menu --version
//
// Exit status: 0 with an id, 1 when the person left the menu (Ctrl+C), 2 for a bad SPEC
// or usage, 3 when there is no terminal to draw on or it is too small. The pocketagent
// script falls back to its whiptail menu on 2 and 3.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/term"
)

var version = "dev"

// The smallest screen the layout works on. A Linux console in VGA text mode is 80x25.
const minW, minH = 60, 16

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usage := func(msg string) int {
		fmt.Fprintf(stderr, "pa-menu: %s\nusage: pa-menu SPEC | pa-menu --dump WxH SPEC | pa-menu --version\n", msg)
		return 2
	}
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintln(stdout, version)
		return 0
	}
	var dumpW, dumpH int
	if len(args) == 3 && args[0] == "--dump" {
		w, h, ok := parseSize(args[1])
		if !ok || w < minW || h < minH {
			return usage(fmt.Sprintf("--dump needs a size of at least %dx%d, like 80x25", minW, minH))
		}
		dumpW, dumpH = w, h
		args = args[2:]
	}
	if len(args) != 1 || strings.HasPrefix(args[0], "--") {
		return usage("expected one SPEC")
	}
	spec, err := readSpec(args[0], stdin)
	if err != nil {
		fmt.Fprintf(stderr, "pa-menu: %v\n", err)
		return 2
	}
	m := newModel(spec)
	if dumpW > 0 {
		rows := render(m, dumpW, dumpH, boxFor())
		fmt.Fprintln(stdout, strings.Join(rows, "\n"))
		return 0
	}
	id, err := interact(m)
	switch {
	case errors.Is(err, errQuit):
		return 1
	case err != nil:
		fmt.Fprintf(stderr, "pa-menu: %v\n", err)
		return 3
	}
	fmt.Fprintln(stdout, id)
	return 0
}

func readSpec(path string, stdin io.Reader) (*Spec, error) {
	if path == "-" {
		return parseSpec(stdin)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseSpec(f)
}

func parseSize(s string) (int, int, bool) {
	a, b, ok := strings.Cut(s, "x")
	if !ok {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(a)
	h, err2 := strconv.Atoi(b)
	return w, h, err1 == nil && err2 == nil
}

var utf8Locale = regexp.MustCompile(`(?i)utf-?8`)

// boxFor picks the line-drawing characters for the locale, as whiptail does.
func boxFor() box {
	for _, v := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if s := os.Getenv(v); s != "" {
			if utf8Locale.MatchString(s) {
				return boxUnicode
			}
			return boxASCII
		}
	}
	return boxASCII
}

var errQuit = errors.New("left the menu")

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
