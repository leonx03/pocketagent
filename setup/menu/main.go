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
	"regexp"
	"strconv"
	"strings"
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
