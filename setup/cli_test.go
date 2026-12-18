package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The command line, end to end: the test binary runs main() when PA_SETUP_MAIN is set.
func TestMain(m *testing.M) {
	if os.Getenv("PA_SETUP_MAIN") == "1" {
		workFactor = 10
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func cli(t *testing.T, stick, input string, args ...string) (string, error) {
	t.Helper()
	c := exec.Command(os.Args[0], append([]string{"--stick", stick}, args...)...)
	c.Env = append(os.Environ(), "PA_SETUP_MAIN=1")
	c.Stdin = strings.NewReader(input)
	out, err := c.CombinedOutput()
	return string(out), err
}

func TestCommandLine(t *testing.T) {
	stick := t.TempDir()
	os.WriteFile(filepath.Join(stick, "POCKETAGENT.txt"), []byte("test"), 0o644)
	run := func(input string, args ...string) string {
		t.Helper()
		out, err := cli(t, stick, input, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}

	// An agent (no terminal, no --stdin) cannot create the vault, and sees no passphrase.
	out, err := cli(t, stick, "", "init")
	if err == nil || !strings.Contains(out, "needs a person at a terminal") {
		t.Fatalf("init without a terminal: %v\n%s", err, out)
	}
	if strings.Contains(out, "shown only now") {
		t.Fatal("init printed a passphrase without a terminal")
	}

	run(testPass+"\n"+testPass+"\n", "init", "--own", "--stdin")
	run(testClaude+"\n", "add", "claude", "--stdin")

	// The target machine: unlock, the agent refreshes its sign-in, a report is written.
	ram, home, reports := t.TempDir(), t.TempDir(), t.TempDir()
	state := filepath.Join(ram, "..", "reports.json")
	out = run(testPass+"\n", "unlock", "--to", ram, "--home", home, "--stdin")
	if !strings.Contains(out, "Unlocked: claude") {
		t.Fatalf("unlock: %s", out)
	}
	writeHome(t, home, claudeCred, testCred)
	out = run("", "sync", "--to", ram, "--home", home)
	if !strings.Contains(out, "Saved to the vault: the sign-in of Claude Code") {
		t.Fatalf("sync: %s", out)
	}
	writeReport(t, reports, "2026-12-18-inventory.md", "# TESTONLY\n")
	out = run("", "reports", "seal", "--from", reports, "--state", state)
	if !strings.Contains(out, "2026-12-18-inventory.md") {
		t.Fatalf("reports seal: %s", out)
	}
	writeHome(t, home, claudeCred, testCredFresh)
	out = run("", "lock", "--to", ram, "--home", home)
	if !strings.Contains(out, "Saved to the vault") || !strings.Contains(out, "Removed from this machine") {
		t.Fatalf("lock: %s", out)
	}
	if left, _ := os.ReadDir(ram); len(left) != 0 {
		t.Fatalf("lock left %v", left)
	}

	// The next boot gets the refreshed sign-in.
	home2 := t.TempDir()
	run(testPass+"\n", "unlock", "--to", t.TempDir(), "--home", home2, "--stdin")
	if data, _ := os.ReadFile(homePath(home2, claudeCred)); string(data) != testCredFresh {
		t.Fatalf("next boot has %q, want the refreshed sign-in", data)
	}

	// Back home.
	out = run("", "status")
	if !strings.Contains(out, "Sign-ins: Claude Code") || !strings.Contains(out, "Reports: 1") {
		t.Fatalf("status: %s", out)
	}
	if out = run("", "reports", "list"); !strings.Contains(out, "2026-12-18-inventory.md") {
		t.Fatalf("reports list: %s", out)
	}
	read := filepath.Join(t.TempDir(), "read")
	out = run(testPass+"\n", "reports", "--to", read, "--stdin")
	if !strings.Contains(out, "Decrypted 1 of 1") {
		t.Fatalf("reports: %s", out)
	}
	if data, _ := os.ReadFile(filepath.Join(read, "2026-12-18-inventory.md")); string(data) != "# TESTONLY\n" {
		t.Fatalf("decrypted report: %q", data)
	}

	// Lock without the stick still wipes RAM.
	ram3, home3 := t.TempDir(), t.TempDir()
	run(testPass+"\n", "unlock", "--to", ram3, "--home", home3, "--stdin")
	out, _ = cli(t, filepath.Join(stick, "gone"), "", "lock", "--to", ram3, "--home", home3)
	if left, _ := os.ReadDir(ram3); len(left) != 0 || !strings.Contains(out, "Could not save") {
		t.Fatalf("lock without the stick: left %v\n%s", left, out)
	}
	if _, err := os.Stat(homePath(home3, claudeCred)); !os.IsNotExist(err) {
		t.Fatal("lock without the stick left the sign-in file")
	}
}
