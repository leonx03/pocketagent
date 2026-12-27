// pocketagent-setup: set up the encrypted vault on a pocketagent stick, and unlock it.
//
// The same program runs on your own computer (Windows, macOS, Linux; it lives on the
// stick's POCKETAGENT drive, in setup/) and on the stick itself. Design:
// docs/decisions/0002-encrypted-vault.md.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/term"
)

const usage = `pocketagent-setup: the encrypted vault on a pocketagent stick

  pocketagent-setup                 guided setup: create the vault, add the Claude Code token
  pocketagent-setup init            create the vault (six random words as passphrase)
  pocketagent-setup init --own      create it with a passphrase you choose
  pocketagent-setup add NAME        store a token or key; no passphrase needed
  pocketagent-setup remove NAME     delete one
  pocketagent-setup status          is there a vault, and which secrets are in it
  pocketagent-setup passwd          change the passphrase
  pocketagent-setup layout          divide the stick's free space: installer slots and PA-DATA
  pocketagent-setup layout plan     show that layout without changing anything
  pocketagent-setup layout redo     make it again (erases the slots and PA-DATA; not the image or the vault)
  pocketagent-setup models          local models on PA-DATA: list, get, verify (models help)
  pocketagent-setup windows         tick what a fresh Windows from the stick does (answer file on PA-WINDOWS; also: plan, remove)
  pocketagent-setup installers      put Windows 11, Ubuntu, Debian and Omarchy installers in the slots
                                    (installers help: every way, with downloads checked)
  pocketagent-setup reports         read the reports from the target machines: decrypts them
                                    into a new folder (or --to DIR) and shows where
  pocketagent-setup reports list    which reports are on the stick; no passphrase needed
  pocketagent-setup version

On the stick itself (pa-vault runs these):
  unlock --to DIR [--home HOME]     decrypt every secret into DIR (RAM), and the agents'
                                    sign-in files into HOME
  sync --to DIR --home HOME         write refreshed sign-in files back to the vault
  lock --to DIR --home HOME         sync, then delete the decrypted secrets and sign-in files
  reports seal --from DIR --state FILE
                                    encrypt new and changed reports in DIR to the stick

NAME is one of: claude, anthropic, openai, gemini, mullvad, tailscale.
Options: --stick DIR   the stick's POCKETAGENT drive (default: found from where this program is)
         --linux=N     layout: the number of Linux installer slots (default 3)
         --stdin       read the passphrase or secret from standard input (for scripts and tests)

Passphrases and tokens are typed into this program's own prompt and never shown.
`

var (
	stickFlag = flag.String("stick", "", "")
	stdinFlag = flag.Bool("stdin", false, "")
	ownFlag   = flag.Bool("own", false, "")
	toFlag    = flag.String("to", "", "")
	homeFlag  = flag.String("home", "", "")
	fromFlag  = flag.String("from", "", "")
	stateFlag = flag.String("state", "", "")
	stdin     = bufio.NewReader(os.Stdin)
)

// version is set by scripts/build-setup.sh.
var version = "dev"

func isWindows() bool { return runtime.GOOS == "windows" }

func main() {
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	// models has flags of its own (decision 0008), so it skips the global ones.
	if len(os.Args) > 1 && os.Args[1] == "models" {
		if err := cmdModels(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "pocketagent-setup:", err)
			os.Exit(1)
		}
		return
	}
	args := parseArgs(os.Args[1:])
	if err := run(args); err != nil {
		fmt.Fprintln(os.Stderr, "pocketagent-setup:", err)
		pauseIfDoubleClicked()
		os.Exit(1)
	}
	pauseIfDoubleClicked()
}

// valueFlags are the flags that take the next argument as their value.
var valueFlags = map[string]bool{
	"stick": true, "to": true, "home": true, "from": true, "state": true,
	"edition": true, "slot": true, "sha256": true, "url": true, "sums": true,
}

// parseArgs lets flags come before or after the command, as people type them.
func parseArgs(in []string) []string {
	var flags, rest []string
	for i := 0; i < len(in); i++ {
		a := in[i]
		switch {
		case valueFlag(a):
			flags = append(flags, a)
			if i+1 < len(in) {
				i++
				flags = append(flags, in[i])
			}
		case strings.HasPrefix(a, "-"):
			flags = append(flags, a)
		default:
			rest = append(rest, a)
		}
	}
	if err := flag.CommandLine.Parse(flags); err != nil {
		os.Exit(2)
	}
	return rest
}

// valueFlag reports whether a is a flag that takes the next argument as its value
// (not --flag=value, which carries its own).
func valueFlag(a string) bool {
	return strings.HasPrefix(a, "-") && !strings.Contains(a, "=") && valueFlags[strings.TrimLeft(a, "-")]
}

func run(args []string) error {
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd == "help" || cmd == "-h" {
		fmt.Print(usage)
		return nil
	}
	if cmd == "version" {
		fmt.Println("pocketagent-setup", version)
		return nil
	}
	stick, err := findStick()
	if cmd == "lock" {
		// Lock wipes RAM even when the stick is gone; it just cannot save anything then.
		return cmdLock(stick, err)
	}
	if err != nil {
		return err
	}
	v := Vault{Dir: filepath.Join(stick, "vault")}

	switch cmd {
	case "":
		return guided(v)
	case "init":
		return cmdInit(v)
	case "add":
		if len(args) != 2 {
			return errors.New("usage: pocketagent-setup add NAME")
		}
		return cmdAdd(v, args[1])
	case "remove":
		if len(args) != 2 {
			return errors.New("usage: pocketagent-setup remove NAME")
		}
		if err := v.Remove(args[1]); err != nil {
			return err
		}
		fmt.Printf("Removed %s from the vault. Revoke it at the provider too if the stick was lost.\n", args[1])
		return nil
	case "status":
		return cmdStatus(v)
	case "passwd":
		return cmdPasswd(v)
	case "unlock":
		return cmdUnlock(v)
	case "layout":
		return cmdLayout(stick, args[1:])
	case "windows":
		return cmdWindows(stick, args[1:])
	case "installers":
		if len(args) > 1 && args[1] == "help" {
			fmt.Println(installersUsage)
			return nil
		}
		return cmdInstallers(stick, args[1:])
	case "sync":
		return cmdSync(v)
	case "reports":
		sub := ""
		if len(args) > 1 {
			sub = args[1]
		}
		switch sub {
		case "", "open":
			return cmdReports(v)
		case "list":
			return cmdReportsList(v)
		case "seal":
			return cmdReportsSeal(v)
		default:
			return fmt.Errorf("unknown command reports %q; see pocketagent-setup help", sub)
		}
	default:
		return fmt.Errorf("unknown command %q; see pocketagent-setup help", cmd)
	}
}

// findStick returns the POCKETAGENT drive: --stick, $POCKETAGENT_STICK, the folder above
// this program when it runs from the stick's setup/ folder, or the current folder.
func findStick() (string, error) {
	if *stickFlag != "" {
		return *stickFlag, nil
	}
	if s := os.Getenv("POCKETAGENT_STICK"); s != "" {
		return s, nil
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		if strings.EqualFold(filepath.Base(dir), "setup") && isStick(filepath.Dir(dir)) {
			return filepath.Dir(dir), nil
		}
	}
	if cwd, err := os.Getwd(); err == nil && isStick(cwd) {
		return cwd, nil
	}
	return "", errors.New("cannot tell where the stick is: run this from the stick's POCKETAGENT drive, or pass --stick DRIVE")
}

// isStick: the folder looks like the root of a POCKETAGENT drive.
func isStick(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "POCKETAGENT.txt"))
	return err == nil
}

func guided(v Vault) error {
	fmt.Printf("pocketagent setup, on the stick at %s\n\n", filepath.Dir(v.Dir))
	if !v.Exists() {
		if err := cmdInit(v); err != nil {
			return err
		}
		fmt.Println()
	}
	names, err := v.Names()
	if err != nil {
		return err
	}
	if !contains(names, "claude") {
		if yes("Add a Claude Code sign-in now?") {
			if err := cmdAdd(v, "claude"); err != nil {
				return err
			}
		}
		fmt.Println()
	}
	if err := cmdStatus(v); err != nil {
		return err
	}
	if reports, _ := v.Reports(); len(reports) > 0 {
		fmt.Println()
		if yes(fmt.Sprintf("There are %d reports from target machines on the stick. Read them now?", len(reports))) {
			return cmdReports(v)
		}
	}
	fmt.Println()
	if yes("Put installers (Windows 11, Ubuntu, Debian, Omarchy) on the stick now?") {
		return cmdInstallers(filepath.Dir(v.Dir), nil)
	}
	return nil
}

func cmdInit(v Vault) error {
	if v.Exists() {
		return ErrVaultExists
	}
	if err := needPerson("creating the vault"); err != nil {
		return err
	}
	var pass string
	if *ownFlag {
		p, err := readSecret("Your passphrase: ")
		if err != nil {
			return err
		}
		pass = normalizePassphrase(p)
		if err := CheckOwnPassphrase(pass); err != nil {
			return err
		}
		again, err := readSecret("The same once more: ")
		if err != nil {
			return err
		}
		if normalizePassphrase(again) != pass {
			return errors.New("the two passphrases differ; nothing was created")
		}
	} else {
		p, err := NewPassphrase()
		if err != nil {
			return err
		}
		pass = p
		fmt.Println("The passphrase of this stick, shown only now. Write it down or store it in your")
		fmt.Println("password manager. Without it the vault cannot be opened, by you or anyone:")
		fmt.Println()
		fmt.Println("    " + pass)
		fmt.Println()
		for tries := 0; ; tries++ {
			again, err := readSecret("Type it back to confirm (it is not shown): ")
			if err != nil {
				return err
			}
			if normalizePassphrase(again) == pass {
				break
			}
			if tries == 2 {
				return errors.New("that did not match three times; nothing was created. Run setup again for a new passphrase")
			}
			fmt.Println("That does not match. Try again.")
		}
		clearScreen()
	}
	fmt.Println("Creating the vault (the passphrase is stretched on purpose: a few seconds)...")
	if err := v.Create(pass); err != nil {
		return err
	}
	fmt.Println("The vault is ready.")
	return nil
}

func cmdAdd(v Vault, name string) error {
	if _, ok := secretKind(name); !ok {
		return fmt.Errorf("unknown secret %q; one of: %s", name, kindNames())
	}
	if !v.Exists() {
		return ErrNoVault
	}
	for _, k := range secretKinds {
		if k.Name == name {
			fmt.Println("Paste " + k.Help + ".")
		}
	}
	if name == "claude" && !*stdinFlag {
		if path, err := exec.LookPath("claude"); err == nil {
			if yes("Claude Code is installed here. Run `claude setup-token` now, to sign in with your browser?") {
				c := exec.Command(path, "setup-token")
				c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
				if err := runInteractive(c); err != nil {
					fmt.Println("claude setup-token ended with:", err)
				}
				fmt.Println()
				fmt.Println("Copy the token it printed (sk-ant-oat01-...) and paste it below.")
				fmt.Println("Stopped it, or signed in with the wrong account? Press Enter to skip.")
			}
		} else {
			fmt.Println("On a computer with Claude Code, run `claude setup-token`, sign in in the browser")
			fmt.Println("and copy the token it prints.")
		}
	}
	value, err := readSecret("Token or key (not shown): ")
	if err != nil {
		return err
	}
	value = strings.TrimSpace(value)
	if value == "" {
		fmt.Printf("Nothing pasted; %s was not stored. Add it later with: pocketagent-setup add %s\n", name, name)
		return nil
	}
	if err := v.Put(name, value); err != nil {
		return err
	}
	fmt.Printf("Stored %s in the vault, encrypted. Clear it from your clipboard.\n", name)
	return nil
}

func cmdStatus(v Vault) error {
	if !v.Exists() {
		fmt.Println("No vault on this stick. Create one with: pocketagent-setup init")
		return nil
	}
	names, err := v.Names()
	if err != nil {
		return err
	}
	fmt.Printf("Vault:   %s\n", v.Dir)
	if len(names) == 0 {
		fmt.Println("Secrets: none yet. Add one with: pocketagent-setup add claude")
	} else {
		fmt.Printf("Secrets: %s\n", strings.Join(names, ", "))
	}
	if files := v.FileNames(); len(files) > 0 {
		fmt.Printf("Sign-ins: %s\n", credAgents(files))
	}
	if reports, err := v.Reports(); err == nil && len(reports) > 0 {
		fmt.Printf("Reports: %d (read them with: pocketagent-setup reports)\n", len(reports))
	}
	return nil
}

func cmdPasswd(v Vault) error {
	if !v.Exists() {
		return ErrNoVault
	}
	if err := needPerson("changing the passphrase"); err != nil {
		return err
	}
	old, err := readSecret("Current passphrase: ")
	if err != nil {
		return err
	}
	if _, err := v.Open(normalizePassphrase(old)); err != nil {
		return err
	}
	var pass string
	if *ownFlag {
		p, err := readSecret("New passphrase: ")
		if err != nil {
			return err
		}
		pass = normalizePassphrase(p)
		if err := CheckOwnPassphrase(pass); err != nil {
			return err
		}
	} else {
		p, err := NewPassphrase()
		if err != nil {
			return err
		}
		pass = p
		fmt.Println("The new passphrase, shown only now:")
		fmt.Println()
		fmt.Println("    " + pass)
		fmt.Println()
	}
	again, err := readSecret("Type the new one back to confirm: ")
	if err != nil {
		return err
	}
	if normalizePassphrase(again) != pass {
		return errors.New("that does not match; the passphrase was not changed")
	}
	clearScreen()
	if err := v.ChangePassphrase(normalizePassphrase(old), pass); err != nil {
		return err
	}
	fmt.Println("Passphrase changed.")
	return nil
}

func cmdUnlock(v Vault) error {
	if *toFlag == "" {
		return errors.New("usage: pocketagent-setup unlock --to DIR")
	}
	if !v.Exists() {
		return ErrNoVault
	}
	for tries := 0; ; tries++ {
		pass, err := readSecret("Passphrase of the vault: ")
		if err != nil {
			return err
		}
		names, err := v.Unlock(normalizePassphrase(pass), *toFlag, *homeFlag)
		if errors.Is(err, ErrBadPassphrase) && tries < 2 && !*stdinFlag {
			fmt.Println("Wrong passphrase. Try again.")
			continue
		}
		if err != nil {
			return err
		}
		if len(names) == 0 {
			fmt.Println("Unlocked. The vault holds no secrets yet.")
		} else {
			fmt.Printf("Unlocked: %s\n", strings.Join(names, ", "))
		}
		return nil
	}
}

func cmdSync(v Vault) error {
	if *toFlag == "" || *homeFlag == "" {
		return errors.New("usage: pocketagent-setup sync --to DIR --home HOME")
	}
	saved, removed, err := v.SyncFiles(*toFlag, *homeFlag)
	if errors.Is(err, ErrNotUnlocked) {
		fmt.Println("The vault is locked in this session, so no sign-ins are written back.")
		return nil
	}
	reportSync(saved, removed)
	return err
}

func reportSync(saved, removed []string) {
	if len(saved) > 0 {
		fmt.Printf("Saved to the vault: the sign-in of %s.\n", credAgents(saved))
	}
	if len(removed) > 0 {
		fmt.Printf("Signed out, so removed from the vault: %s.\n", credAgents(removed))
	}
}

// cmdLock writes refreshed sign-ins back if it can, then wipes the decrypted copies. A
// failed save does not stop the wipe: locking is about the machine in front of you.
func cmdLock(stick string, stickErr error) error {
	if *toFlag == "" {
		return errors.New("usage: pocketagent-setup lock --to DIR --home HOME")
	}
	var saveErr error
	v := Vault{Dir: filepath.Join(stick, "vault")}
	_, sessErr := readSession(*toFlag)
	switch {
	case sessErr != nil || *homeFlag == "":
		// Not unlocked in this session: nothing of the vault's to save.
	case stickErr != nil || !v.Exists():
		saveErr = errors.New("the stick's vault is not reachable")
	default:
		saved, removed, err := v.SyncFiles(*toFlag, *homeFlag)
		reportSync(saved, removed)
		saveErr = err
	}
	if saveErr != nil {
		fmt.Println("Could not save every refreshed sign-in to the vault:", saveErr)
		fmt.Println("If an agent refreshed its sign-in, it may ask you to sign in again next time.")
	}
	gone, err := Wipe(*toFlag, *homeFlag)
	if err != nil {
		return fmt.Errorf("could not wipe everything: %w", err)
	}
	if len(gone) > 0 {
		fmt.Printf("Removed from this machine: the sign-in of %s.\n", credAgents(gone))
	}
	return saveErr
}

func cmdReportsSeal(v Vault) error {
	if *fromFlag == "" || *stateFlag == "" {
		return errors.New("usage: pocketagent-setup reports seal --from DIR --state FILE")
	}
	sealed, err := v.SealReports(*fromFlag, *stateFlag)
	if len(sealed) > 0 {
		fmt.Printf("Encrypted to the stick: %s\n", strings.Join(sealed, ", "))
	}
	return err
}

func cmdReportsList(v Vault) error {
	list, err := v.Reports()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("No reports on this stick yet.")
		return nil
	}
	for _, r := range list {
		fmt.Printf("%s  %7d bytes  %s\n", r.Modified.Local().Format("2006-01-02 15:04"), r.Size, r.Name)
	}
	return nil
}

// cmdReports decrypts every report into a new private folder (or --to) and opens it.
func cmdReports(v Vault) error {
	if !v.Exists() {
		return ErrNoVault
	}
	list, err := v.Reports()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("No reports on this stick yet.")
		return nil
	}
	dir := *toFlag
	pass, err := readSecret("Passphrase of the vault: ")
	if err != nil {
		return err
	}
	id, err := v.Open(normalizePassphrase(pass))
	if err != nil {
		return err
	}
	if dir == "" {
		if dir, err = os.MkdirTemp("", "pocketagent-reports-"); err != nil {
			return err
		}
	}
	done, err := v.openReports(id, dir)
	fmt.Printf("Decrypted %d of %d reports into:\n\n    %s\n\n", len(done), len(list), dir)
	fmt.Println("They are plain text there, on this computer. Delete the folder when you are done.")
	if len(done) > 0 && !*stdinFlag {
		openFolder(dir)
	}
	return err
}

// openFolder shows the folder in Explorer or Finder; elsewhere the printed path does.
func openFolder(dir string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("explorer", dir)
	case "darwin":
		c = exec.Command("open", dir)
	default:
		return
	}
	_ = c.Start()
}

// needPerson refuses to show or set a passphrase unless a person is at a terminal. An
// agent's tool calls have none, so the passphrase never passes through an agent.
func needPerson(what string) error {
	if *stdinFlag {
		return nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return fmt.Errorf("%s needs a person at a terminal: run this in a terminal window of your own, not through an agent", what)
	}
	return nil
}

// readSecret reads a line without echo from the terminal, or a plain line with --stdin.
func readSecret(prompt string) (string, error) {
	if *stdinFlag {
		line, err := stdin.ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("nothing on standard input")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("this needs a terminal to type into (or --stdin)")
	}
	fmt.Print(prompt)
	b, err := term.ReadPassword(fd)
	fmt.Println()
	return string(b), err
}

func yes(question string) bool {
	if *stdinFlag {
		return false
	}
	fmt.Print(question + " [Y/n] ")
	line, _ := stdin.ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "" || a == "y" || a == "yes" || a == "j" || a == "ja"
}

// clearScreen takes the passphrase off the screen once it is confirmed.
func clearScreen() {
	if term.IsTerminal(int(os.Stdout.Fd())) {
		fmt.Print("\033[2J\033[3J\033[H")
	}
}

// pauseIfDoubleClicked keeps the window open on Windows when the program was started from
// Explorer, which closes the console the moment the program ends.
func pauseIfDoubleClicked() {
	if isWindows() && len(os.Args) == 1 && term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Print("\nPress Enter to close this window. ")
		_, _ = stdin.ReadString('\n')
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func kindNames() string {
	var n []string
	for _, k := range secretKinds {
		n = append(n, k.Name)
	}
	return strings.Join(n, ", ")
}
