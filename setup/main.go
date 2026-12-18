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
  pocketagent-setup unlock --to DIR decrypt every secret into DIR (on the stick: RAM)
  pocketagent-setup layout          divide the stick's free space: installer slots and PA-DATA
  pocketagent-setup layout plan     show that layout without changing anything
  pocketagent-setup installers      put Windows 11, Ubuntu, Debian and Omarchy installers in the slots
                                    (installers help: every way, with downloads checked)
  pocketagent-setup version

NAME is one of: claude, anthropic, openai, gemini.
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
	stdin     = bufio.NewReader(os.Stdin)
)

// version is set by scripts/build-setup.sh.
var version = "dev"

func isWindows() bool { return runtime.GOOS == "windows" }

func main() {
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	args := parseArgs(os.Args[1:])
	if err := run(args); err != nil {
		fmt.Fprintln(os.Stderr, "pocketagent-setup:", err)
		pauseIfDoubleClicked()
		os.Exit(1)
	}
	pauseIfDoubleClicked()
}

// valueFlags are the flags that take the next argument as their value.
var valueFlags = map[string]bool{"stick": true, "to": true, "edition": true, "slot": true, "sha256": true, "url": true, "sums": true}

// parseArgs lets flags come before or after the command, as people type them.
func parseArgs(in []string) []string {
	var flags, rest []string
	for i := 0; i < len(in); i++ {
		a := in[i]
		switch {
		case valueFlags[strings.TrimLeft(a, "-")] && !strings.Contains(a, "="):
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
	case "installers":
		if len(args) > 1 && args[1] == "help" {
			fmt.Println(installersUsage)
			return nil
		}
		return cmdInstallers(stick, args[1:])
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
	return cmdStatus(v)
}

func cmdInit(v Vault) error {
	if v.Exists() {
		return ErrVaultExists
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
				if err := c.Run(); err != nil {
					fmt.Println("claude setup-token ended with:", err)
				}
				fmt.Println()
				fmt.Println("Copy the token it printed (sk-ant-oat01-...) and paste it below.")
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
	return nil
}

func cmdPasswd(v Vault) error {
	if !v.Exists() {
		return ErrNoVault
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
		names, err := v.Unlock(normalizePassphrase(pass), *toFlag)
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
