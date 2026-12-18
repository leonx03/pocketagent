// pocketagent-setup windows: tick what a fresh Windows from the stick does, and write the
// answer file to the PA-WINDOWS partition (package E1, decision 0009).
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// The partition the Windows installer lives on (decision 0003).
const windowsLabel = "PA-WINDOWS"

func cmdWindows(stick string, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "", "plan", "remove":
	default:
		return errors.New("usage: pocketagent-setup windows [plan|remove] [--to DIR]")
	}

	if sub == "plan" {
		c := DefaultWindowsChoices()
		c.AccountName = "pocketagent"
		debloat, _ := os.ReadFile(filepath.Join(stick, "debloat", "pocketagent-debloat.ps1"))
		out, err := RenderAnswerFile(c, string(debloat), version)
		if err != nil {
			return err
		}
		fmt.Println("The answer file with the advised choices (account name as an example); nothing is written:")
		fmt.Println()
		_, err = os.Stdout.Write(out)
		return err
	}

	dir, err := windowsDir()
	if err != nil {
		return err
	}
	target := filepath.Join(dir, AnswerFileName)
	existing, err := os.ReadFile(target)
	switch {
	case err == nil && !IsOurAnswerFile(existing):
		return fmt.Errorf("%s exists and was not written by pocketagent-setup; it is left alone. Remove it yourself if you mean to", target)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	}

	if sub == "remove" {
		if existing == nil {
			fmt.Printf("There is no answer file on %s: the Windows installer there is a plain one.\n", dir)
			return nil
		}
		if err := os.Remove(target); err != nil {
			return err
		}
		fmt.Printf("Removed %s. The Windows installer on the stick is a plain one again.\n", target)
		return nil
	}

	if _, err := os.Stat(filepath.Join(dir, "sources")); err != nil {
		fmt.Printf("Note: %s has no Windows installer yet (no sources folder). Put Windows there first\n"+
			"(pocketagent-setup installers), then run this: filling the slot empties it, answer file included.\n\n", dir)
	}
	debloat, err := os.ReadFile(filepath.Join(stick, "debloat", "pocketagent-debloat.ps1"))
	if err != nil {
		debloat = nil
	}

	in := stdin
	c, ok := askWindowsChoices(in, debloat != nil)
	if !ok {
		fmt.Println("Nothing was written.")
		return nil
	}
	out, err := RenderAnswerFile(c, string(debloat), version)
	if err != nil {
		return err
	}
	fmt.Println()
	fmt.Println("The plan:")
	for _, l := range c.Summary() {
		fmt.Println("  - " + l)
	}
	fmt.Printf("\nThis writes %s. You can read it with any text editor; it holds no password.\n", target)
	fmt.Print("Type yes to write it: ")
	if a, _ := in.ReadString('\n'); !isYes(a) {
		fmt.Println("Nothing was written.")
		return nil
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}
	fmt.Printf("Written: %s.\nStart the Windows installer from the firmware boot menu (%s); it follows these choices.\n", target, windowsLabel)
	fmt.Println("To go back to a plain installer: pocketagent-setup windows remove")
	fmt.Println("After putting a newer Windows in the slot (pocketagent-setup installers), run this again.")
	return nil
}

func isYes(a string) bool {
	a = strings.ToLower(strings.TrimSpace(a))
	return a == "yes" || a == "ja"
}

// windowChoiceItem is one line of the list the person ticks.
type windowChoiceItem struct {
	title string
	get   func(*WindowsChoices) *bool
}

var windowChoiceItems = []windowChoiceItem{
	{"Remove preinstalled apps (the default Apps items of the debloat list)", func(c *WindowsChoices) *bool { return &c.RemoveApps }},
	{"No ads and suggestions in Start, Settings, lock screen, search", func(c *WindowsChoices) *bool { return &c.NoAds }},
	{"Minimal diagnostic data, privacy page answered with everything off", func(c *WindowsChoices) *bool { return &c.MinTelemetry }},
	{"A local account instead of a Microsoft account", func(c *WindowsChoices) *bool { return &c.LocalAccount }},
	{"Show the list and ask yes at the first sign-in (advised)", func(c *WindowsChoices) *bool { return &c.Confirm }},
}

// askWindowsChoices shows the list until the person types go (true) or q (false).
func askWindowsChoices(in *bufio.Reader, haveDebloat bool) (WindowsChoices, bool) {
	c := DefaultWindowsChoices()
	if !haveDebloat {
		fmt.Println("Note: debloat/pocketagent-debloat.ps1 is not on this POCKETAGENT drive, so apps, ads and")
		fmt.Println("diagnostic data cannot be chosen. Update the stick's image to get it.")
		c.RemoveApps, c.NoAds, c.MinTelemetry = false, false, false
	}
	for {
		fmt.Println()
		fmt.Println("A fresh Windows from this stick: what should it do?")
		for i, it := range windowChoiceItems {
			box := "[ ]"
			if *it.get(&c) {
				box = "[x]"
			}
			fmt.Printf("  %d  %s  %s\n", i+1, box, it.title)
		}
		fmt.Println("     [x]  Keep the Microsoft Store (always)")
		fmt.Print("Type a number to switch it, go to continue, q to quit: ")
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return c, false
		}
		t := strings.ToLower(strings.TrimSpace(line))
		switch t {
		case "q", "quit":
			return c, false
		case "go", "g":
			if c.LocalAccount {
				name, ok := askAccountName(in)
				if !ok {
					return c, false
				}
				c.AccountName = name
			}
			return c, true
		}
		n, err := strconv.Atoi(t)
		if err != nil || n < 1 || n > len(windowChoiceItems) {
			fmt.Println("  type a number from the list, go or q")
			continue
		}
		if n <= 3 && !haveDebloat {
			fmt.Println("  not available without the debloat script")
			continue
		}
		p := windowChoiceItems[n-1].get(&c)
		*p = !*p
	}
}

func askAccountName(in *bufio.Reader) (string, bool) {
	for {
		fmt.Print("Name of the local account (it shows on the sign-in screen): ")
		line, err := in.ReadString('\n')
		if err != nil && line == "" {
			return "", false
		}
		name := strings.TrimSpace(line)
		if err := ValidateAccountName(name); err != nil {
			fmt.Println("  " + err.Error())
			continue
		}
		return name, true
	}
}

// windowsDir finds the PA-WINDOWS partition: --to, or by its label.
func windowsDir() (string, error) {
	if *toFlag != "" {
		return *toFlag, nil
	}
	notFound := fmt.Errorf("cannot find the %s drive: make the layout first (pocketagent-setup layout), or pass --to DIR", windowsLabel)
	switch runtime.GOOS {
	case "windows":
		out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command",
			"(Get-Volume -FileSystemLabel '"+windowsLabel+"' -ErrorAction SilentlyContinue | Select-Object -First 1).DriveLetter").Output()
		l := strings.TrimSpace(string(out))
		if err != nil || len(l) != 1 {
			return "", notFound
		}
		return l + `:\`, nil
	case "darwin":
		d := "/Volumes/" + windowsLabel
		if _, err := os.Stat(d); err != nil {
			return "", notFound
		}
		return d, nil
	default:
		out, err := exec.Command("lsblk", "-rno", "LABEL,MOUNTPOINT").Output()
		if err != nil {
			return "", notFound
		}
		if d := mountOfLabel(string(out), windowsLabel); d != "" {
			return d, nil
		}
		return "", fmt.Errorf("the %s drive is not mounted (or not there): mount it, or pass --to DIR", windowsLabel)
	}
}

// mountOfLabel reads `lsblk -rno LABEL,MOUNTPOINT`, which writes a space as \x20.
func mountOfLabel(lsblk, label string) string {
	for _, l := range strings.Split(lsblk, "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.ReplaceAll(f[0], `\x20`, " ") == label {
			return strings.ReplaceAll(f[1], `\x20`, " ")
		}
	}
	return ""
}
