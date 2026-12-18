package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeReport(t *testing.T, dir, name, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSealReports(t *testing.T) {
	v := newTestVault(t)
	from := t.TempDir()
	state := filepath.Join(t.TempDir(), "run", "reports.json")
	writeReport(t, from, "2026-12-18-inventory.md", "# Inventory\nTESTONLY machine\n")
	writeReport(t, from, ".hidden.md", "skip me")
	os.Mkdir(filepath.Join(from, "folder"), 0o700)

	sealed, err := v.SealReports(from, state)
	if err != nil || strings.Join(sealed, ",") != "2026-12-18-inventory.md" {
		t.Fatalf("first seal: %v %v", sealed, err)
	}
	raw, _ := os.ReadFile(filepath.Join(v.reportsDir(), "2026-12-18-inventory.md.age"))
	if len(raw) == 0 || strings.Contains(string(raw), "TESTONLY") {
		t.Fatal("the report is not on the stick, or not encrypted")
	}

	// Unchanged: not written again. Changed: sealed again under the same name.
	if sealed, _ := v.SealReports(from, state); len(sealed) != 0 {
		t.Fatalf("an unchanged report was sealed again: %v", sealed)
	}
	writeReport(t, from, "2026-12-18-inventory.md", "# Inventory\nTESTONLY machine, more\n")
	if sealed, _ := v.SealReports(from, state); strings.Join(sealed, ",") != "2026-12-18-inventory.md" {
		t.Fatalf("a changed report: %v", sealed)
	}

	// The next boot (a new state file), another machine, the same report name: it must
	// not replace the first one.
	from2 := t.TempDir()
	state2 := filepath.Join(t.TempDir(), "reports.json")
	writeReport(t, from2, "2026-12-18-inventory.md", "# Inventory\nTESTONLY other machine\n")
	sealed, err = v.SealReports(from2, state2)
	if err != nil || strings.Join(sealed, ",") != "2026-12-18-inventory-2.md" {
		t.Fatalf("same name on a second machine: %v %v", sealed, err)
	}
	writeReport(t, from2, "2026-12-18-inventory.md", "# Inventory\nTESTONLY other machine, more\n")
	if sealed, _ := v.SealReports(from2, state2); strings.Join(sealed, ",") != "2026-12-18-inventory-2.md" {
		t.Fatalf("the second machine's report moved: %v", sealed)
	}

	// At home: list without the passphrase, open with it.
	list, err := v.Reports()
	if err != nil || len(list) != 2 {
		t.Fatalf("Reports: %v %v", list, err)
	}
	out := filepath.Join(t.TempDir(), "read")
	done, err := v.OpenReports(testPass, out)
	if err != nil || len(done) != 2 {
		t.Fatalf("OpenReports: %v %v", done, err)
	}
	got, _ := os.ReadFile(filepath.Join(out, "2026-12-18-inventory-2.md"))
	if string(got) != "# Inventory\nTESTONLY other machine, more\n" {
		t.Fatalf("decrypted report: %q", got)
	}
	if _, err := v.OpenReports("wrong words here", t.TempDir()); !errors.Is(err, ErrBadPassphrase) {
		t.Fatalf("OpenReports with a wrong passphrase: %v", err)
	}
}

func TestSealReportsEdgeCases(t *testing.T) {
	// No vault: nothing goes to the stick, in plain text or otherwise.
	nv := Vault{Dir: filepath.Join(t.TempDir(), "vault")}
	from := t.TempDir()
	writeReport(t, from, "r.md", "x")
	if _, err := nv.SealReports(from, filepath.Join(t.TempDir(), "s.json")); !errors.Is(err, ErrNoVault) {
		t.Fatalf("seal without a vault: %v", err)
	}
	if _, err := os.Stat(nv.reportsDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("seal without a vault wrote to the stick")
	}

	v := newTestVault(t)
	// No reports folder yet: fine.
	if sealed, err := v.SealReports(filepath.Join(t.TempDir(), "none"), filepath.Join(t.TempDir(), "s.json")); err != nil || len(sealed) != 0 {
		t.Fatalf("missing folder: %v %v", sealed, err)
	}
	// Links are skipped; a report too large is named in the error, the rest still sealed.
	from = t.TempDir()
	writeReport(t, from, "ok.md", "fine")
	if !isWindows() {
		os.Symlink("/etc/hostname", filepath.Join(from, "link.md"))
	}
	big := filepath.Join(from, "big.log")
	f, _ := os.Create(big)
	f.Truncate(maxReport + 1)
	f.Close()
	sealed, err := v.SealReports(from, filepath.Join(t.TempDir(), "s.json"))
	if err == nil || !strings.Contains(err.Error(), "big.log") {
		t.Fatalf("a too-large report should be named in the error: %v", err)
	}
	if strings.Join(sealed, ",") != "ok.md" {
		t.Fatalf("sealed %v, want only ok.md", sealed)
	}
	for _, bad := range []string{"", ".x", "a/b", `a\\b`, "a:b"} {
		if reportName(bad) {
			t.Errorf("reportName(%q) should be false", bad)
		}
	}
}
