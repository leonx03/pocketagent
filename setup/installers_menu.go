// The numbered menu of `pocketagent-setup installers` (decision 0007): what a person at a
// terminal gets without a subcommand. Each choice ends in the same checked routes as the
// subcommands: `get` for Ubuntu, Debian and Omarchy, `add windows FILE` with the SHA-256
// from Microsoft's page for Windows.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// menuItems is the main menu, in the order of the default set.
var menuItems = []struct{ Name, Label string }{
	{"windows", "Windows 11"},
	{"ubuntu", "Ubuntu (desktop or server)"},
	{"debian", "Debian (netinst or dvd)"},
	{"omarchy", "Omarchy (needs Secure Boot off)"},
}

// editionLabels says what each edition is, for the numbered choice.
var editionLabels = map[string]string{
	"desktop": "Desktop: with a graphical desktop (the usual choice, about 6 GB)",
	"server":  "Server: text only, no desktop (about 3 GB)",
	"netinst": "Netinst: small, gets the rest from the internet while it installs (the usual choice, under 1 GB)",
	"dvd":     "DVD: everything on it, installs without internet (about 4 GB)",
}

// openURL opens a web page in the default browser; tests replace it.
var openURL = osOpenURL

func osOpenURL(u string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		c = exec.Command("open", u)
	default:
		p, err := exec.LookPath("xdg-open")
		if err != nil {
			return err
		}
		c = exec.Command(p, u)
	}
	return c.Start()
}

// downloadDirs is where the menu looks for a Windows ISO the person downloaded; tests
// replace it.
var downloadDirs = func() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, "Downloads")}
}

// pick shows numbered options and returns the index of the one the person types. ok is
// false when the input ends (no person, or Ctrl+D/Ctrl+Z).
func pick(out io.Writer, options []string) (int, bool) {
	for i, o := range options {
		fmt.Fprintf(out, "  %d. %s\n", i+1, o)
	}
	for {
		fmt.Fprintf(out, "Type a number (1-%d) and press Enter: ", len(options))
		line, err := stdin.ReadString('\n')
		n, convErr := strconv.Atoi(strings.TrimSpace(line))
		if convErr == nil && n >= 1 && n <= len(options) {
			return n - 1, true
		}
		if err != nil {
			fmt.Fprintln(out)
			return -1, false
		}
		fmt.Fprintf(out, "That is not one of the numbers 1 to %d.\n", len(options))
	}
}

// readAnswer reads one line; ok is false when the input ended.
func readAnswer() (string, bool) {
	line, err := stdin.ReadString('\n')
	return strings.TrimSpace(line), err == nil || line != ""
}

// where says what the stick holds of an installer, for the menu.
func (in *installRun) where(name string) string {
	for _, s := range in.slots {
		if s.Manifest != nil && s.Manifest.Name == name {
			return "on the stick, in " + s.Label
		}
	}
	return "not on the stick yet"
}

// menu is the numbered main menu. A choice that fails says why and comes back here.
func (in *installRun) menu() error {
	for {
		fmt.Fprintln(in.out)
		in.status()
		fmt.Fprintln(in.out, "\nWhat do you want to put on the stick?")
		var opts []string
		for _, it := range menuItems {
			opts = append(opts, fmt.Sprintf("%-32s [%s]", it.Label, in.where(it.Name)))
		}
		opts = append(opts, "Done")
		i, ok := pick(in.out, opts)
		if !ok || i == len(menuItems) {
			return nil
		}
		name := menuItems[i].Name
		fmt.Fprintln(in.out)
		var err error
		if name == "windows" {
			err = in.menuWindows()
		} else {
			err = in.menuLinux(name)
		}
		in.slot = ""
		if err != nil {
			fmt.Fprintf(in.out, "\nThat did not work: %v\n", err)
		}
	}
}

// menuLinux asks for the edition and, when every Linux slot is taken, which one to
// replace; then downloads and checks the installer as `installers get` does.
func (in *installRun) menuLinux(name string) error {
	inst, _ := findInstaller(name)
	if !inst.SecureBoot {
		fmt.Fprintf(in.out, "Note: %s's installer only starts with Secure Boot off. The stick never changes\n"+
			"that; on each machine you decide whether to switch it off in the firmware.\n", inst.Title)
		i, ok := pick(in.out, []string{"Download it anyway", "Back to the menu"})
		if !ok || i != 0 {
			return nil
		}
	}
	edition := ""
	if len(inst.Editions) > 0 {
		fmt.Fprintf(in.out, "Which %s?\n", inst.Title)
		var opts []string
		for _, e := range inst.Editions {
			l := editionLabels[e]
			if l == "" {
				l = e
			}
			opts = append(opts, l)
		}
		opts = append(opts, "Back to the menu")
		i, ok := pick(in.out, opts)
		if !ok || i == len(inst.Editions) {
			return nil
		}
		edition = inst.Editions[i]
	}
	if ok, err := in.menuSlot(inst); !ok || err != nil {
		return err
	}
	return in.getEdition(name, edition)
}

// menuSlot lets the person pick a Linux slot to replace when none is free. ok is false
// when they went back.
func (in *installRun) menuSlot(inst Installer) (bool, error) {
	_, err := chooseSlot(in.slots, inst.Name, inst.Windows, *slotFlag)
	if err == nil || inst.Windows || *slotFlag != "" {
		return true, err
	}
	var linux []Slot
	for _, s := range in.slots {
		if s.Label != "PA-WINDOWS" {
			linux = append(linux, s)
		}
	}
	if len(linux) == 0 {
		return false, err
	}
	fmt.Fprintln(in.out, "Every Linux slot is taken. Which one should it replace?")
	var opts []string
	for _, s := range linux {
		what := "files pocketagent-setup did not put there"
		if s.Manifest != nil {
			what = s.Manifest.Title
		}
		opts = append(opts, s.Label+": now "+what)
	}
	opts = append(opts, "Back to the menu")
	i, ok := pick(in.out, opts)
	if !ok || i == len(linux) {
		return false, nil
	}
	in.slot = linux[i].Label
	return true, nil
}

// foundISO is a Windows ISO the menu found on this computer.
type foundISO struct {
	Path string
	Size int64
}

// findWindowsISOs lists the Win*.iso files in dirs, newest first, each once.
func findWindowsISOs(dirs ...string) []foundISO {
	type f struct {
		foundISO
		info os.FileInfo
	}
	var all []f
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			n := strings.ToLower(e.Name())
			if !strings.HasPrefix(n, "win") || !strings.HasSuffix(n, ".iso") || !e.Type().IsRegular() {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			dup := false
			for _, x := range all {
				if os.SameFile(x.info, info) {
					dup = true
				}
			}
			if !dup {
				all = append(all, f{foundISO{filepath.Join(d, e.Name()), info.Size()}, info})
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].info.ModTime().After(all[j].info.ModTime()) })
	out := make([]foundISO, len(all))
	for i, x := range all {
		out[i] = x.foundISO
	}
	return out
}

// isoLanguage reads the language from the name Microsoft gives its ISOs, such as
// Win11_25H2_Dutch_x64.iso; "" when the name is not like that.
func isoLanguage(file string) string {
	parts := strings.Split(strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)), "_")
	if len(parts) < 4 || !strings.HasPrefix(strings.ToLower(parts[len(parts)-1]), "x64") {
		return ""
	}
	return parts[len(parts)-2]
}

const windowsDownloadSteps = `Download Windows 11 from Microsoft, in your browser:
  1. On the page, go to "Download Windows 11 Disk Image (ISO) for x64 devices".
  2. Choose "Windows 11 (multi-edition ISO for x64 devices)" and click "Download now".
  3. Choose the language Windows should have and click "Confirm".
  4. Click "64-bit Download". The ISO (about 7 GB, named like Win11_25H2_Dutch_x64.iso)
     goes to your Downloads folder.
  5. Keep the page open: the SHA-256 you need after the download is on it.
(Microsoft does not allow other programs to download Windows, so you do this step.)`

// menuWindows finds a Windows ISO the person downloaded, or helps them download one, and
// then asks for the SHA-256 that Microsoft's page shows: the one check Microsoft offers.
func (in *installRun) menuWindows() error {
	inst, _ := findInstaller("windows")
	for {
		dirs := append(downloadDirs(), in.isos)
		isos := findWindowsISOs(dirs...)
		if len(isos) == 0 {
			fmt.Fprintf(in.out, "No Windows ISO (Win*.iso) found in %s.\n", strings.Join(dirs, " or "))
		} else {
			fmt.Fprintln(in.out, "Windows ISOs found on this computer:")
		}
		var opts []string
		for _, f := range isos {
			opts = append(opts, fmt.Sprintf("Use %s (%s)", f.Path, human(f.Size)))
		}
		opts = append(opts, "Download one: open Microsoft's page and show me the steps",
			"Type the path of an ISO myself", "Back to the menu")
		i, ok := pick(in.out, opts)
		switch {
		case !ok || i == len(opts)-1:
			return nil
		case i < len(isos):
			return in.addWindows(inst, isos[i].Path)
		case i == len(isos):
			fmt.Fprintln(in.out)
			in.openPage(inst.Home)
			fmt.Fprintln(in.out, windowsDownloadSteps)
			fmt.Fprint(in.out, "\nPress Enter when the download has finished. ")
			if _, ok := readAnswer(); !ok {
				return nil
			}
			fmt.Fprintln(in.out)
		default:
			fmt.Fprint(in.out, "Path of the ISO (Enter goes back): ")
			p, _ := readAnswer()
			p = strings.Trim(p, `"'`)
			if p == "" {
				continue
			}
			return in.addWindows(inst, p)
		}
	}
}

// openPage opens a page in the browser, and always prints its address too.
func (in *installRun) openPage(u string) {
	if err := openURL(u); err != nil {
		fmt.Fprintf(in.out, "Open this page in your browser: %s\n", u)
		return
	}
	fmt.Fprintf(in.out, "Your browser opens %s\n(if it does not, type that address yourself).\n", u)
}

// addWindows asks for the SHA-256 from Microsoft's page, with the steps to find it, and
// puts the ISO in PA-WINDOWS when it matches.
func (in *installRun) addWindows(inst Installer, file string) error {
	if err := in.fitsSlot(inst, file); err != nil {
		return err
	}
	line := "the line for the language of your ISO"
	if l := isoLanguage(file); l != "" {
		line = fmt.Sprintf("the line for %s (the language in the file name)", l)
	}
	fmt.Fprintf(in.out, "\nNow the SHA-256 of %s. Microsoft shows it on its download page;\n", filepath.Base(file))
	fmt.Fprintln(in.out, "it is how pocketagent-setup knows the file is Microsoft's own and complete.")
	fmt.Fprintln(in.out, "  1. On Microsoft's page, below the \"64-bit Download\" button, click \"Verify your download\".")
	fmt.Fprintln(in.out, "     Page closed? Open it again and choose the same edition and language, then")
	fmt.Fprintln(in.out, "     \"Confirm\": the link appears again. You do not need to download it again.")
	fmt.Fprintf(in.out, "  2. A list of SHA-256 codes opens, one per language. Find %s.\n", line)
	fmt.Fprintln(in.out, "  3. Select that code (64 letters and digits), copy it (Ctrl+C) and paste it here")
	fmt.Fprintln(in.out, "     (Ctrl+V or right-click).")
	i, ok := pick(in.out, []string{"Microsoft's page is open: I paste the code now", "Open Microsoft's page for me first", "Back to the menu"})
	if !ok || i == 2 {
		return nil
	}
	if i == 1 {
		in.openPage(inst.Home)
	}
	for tries := 0; ; tries++ {
		fmt.Fprint(in.out, "Paste the SHA-256 (Enter goes back): ")
		s, ok := readAnswer()
		if !ok || s == "" {
			return nil
		}
		if _, err := NormalizeSum(s); err != nil {
			if tries == 2 {
				return err
			}
			fmt.Fprintln(in.out, "That is not a SHA-256: it is 64 characters, 0-9 and a-f. Copy the whole code.")
			continue
		}
		err := in.addFile(inst.Name, file, s)
		if err != nil && strings.Contains(err.Error(), "not the file the page describes") {
			return fmt.Errorf("%w\n  Check that you copied the code for the same language as the ISO; if it is the right\n"+
				"  code, the download is damaged or not Microsoft's: delete it and download it again", err)
		}
		return err
	}
}

// offerLayout runs when the stick has no PA-DATA partition yet: the slots come from
// `pocketagent-setup layout`, which needs administrator rights. ran is true when the
// layout was made, so the menu can go on.
func offerLayout(stick string, out io.Writer) (ran bool, err error) {
	fmt.Fprintln(out, "This stick has no installer slots yet. `pocketagent-setup layout` makes them: it")
	fmt.Fprintln(out, "divides the free space after the first 8 GiB into PA-WINDOWS, PA-LINUX1 to 3 and")
	fmt.Fprintln(out, "PA-DATA. Anything in that free space is erased; the image and the vault stay.")
	if !isAdmin() {
		fmt.Fprintln(out, "\nThat needs administrator rights, and this window does not have them:")
		fmt.Fprintln(out, adminSteps)
		return false, nil
	}
	i, ok := pick(out, []string{"Make the slots now", "Not now"})
	if !ok || i != 0 {
		return false, nil
	}
	if err := cmdLayout(stick, nil); err != nil {
		return false, err
	}
	fmt.Fprintln(out)
	return true, nil
}

var errMenuNoSlots = errors.New("the stick has no PA-DATA partition yet: run `pocketagent-setup layout` first (decision 0003)")
