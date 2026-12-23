package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Test values only, valid nowhere: the prefix the check needs, never the full shape of a real
// key, because secret scanners report that shape (scripts/lint.sh refuses it).
const (
	testPass   = "alpha bravo charlie delta echo foxtrot"
	testClaude = "sk-ant-oat01-TESTONLY-not-a-real-token-0000000000"
)

func newTestVault(t *testing.T) Vault {
	t.Helper()
	workFactor = 10 // fast in tests; the real one is 19
	v := Vault{Dir: filepath.Join(t.TempDir(), "vault")}
	if err := v.Create(testPass); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCreateOpenAndWrongPassphrase(t *testing.T) {
	v := newTestVault(t)
	if !v.Exists() {
		t.Fatal("vault should exist")
	}
	if err := v.Create(testPass); !errors.Is(err, ErrVaultExists) {
		t.Fatalf("second Create: got %v, want ErrVaultExists", err)
	}
	if _, err := v.Open(testPass); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := v.Open("wrong words here"); !errors.Is(err, ErrBadPassphrase) {
		t.Fatalf("Open with a wrong passphrase: got %v, want ErrBadPassphrase", err)
	}
	rcpt, err := os.ReadFile(v.recipientPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(rcpt), "age1pq1") {
		t.Fatalf("recipient is not a post-quantum hybrid key: %.20s", rcpt)
	}
	id, err := os.ReadFile(v.identityPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(id), "AGE-SECRET-KEY") {
		t.Fatal("the vault key is stored in plain text")
	}
}

func TestPutWithoutPassphraseAndUnlock(t *testing.T) {
	v := newTestVault(t)
	if err := v.Put("claude", testClaude); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(v.secretPath("claude"))
	if strings.Contains(string(raw), "sk-ant") {
		t.Fatal("the secret is stored in plain text")
	}
	names, err := v.Names()
	if err != nil || len(names) != 1 || names[0] != "claude" {
		t.Fatalf("Names: %v %v", names, err)
	}

	out := filepath.Join(t.TempDir(), "run")
	got, err := v.Unlock(testPass, out, "")
	if err != nil || len(got) != 1 {
		t.Fatalf("Unlock: %v %v", got, err)
	}
	value, err := os.ReadFile(filepath.Join(out, "CLAUDE_CODE_OAUTH_TOKEN"))
	if err != nil || string(value) != testClaude {
		t.Fatalf("unlocked value: %q %v", value, err)
	}
	if !isWindows() {
		st, _ := os.Stat(out)
		if st.Mode().Perm() != 0o700 {
			t.Fatalf("unlock folder mode %v, want 0700", st.Mode().Perm())
		}
		fst, _ := os.Stat(filepath.Join(out, "CLAUDE_CODE_OAUTH_TOKEN"))
		if fst.Mode().Perm() != 0o600 {
			t.Fatalf("secret file mode %v, want 0600", fst.Mode().Perm())
		}
	}

	if _, err := v.Unlock("wrong words here", t.TempDir(), ""); !errors.Is(err, ErrBadPassphrase) {
		t.Fatalf("Unlock with a wrong passphrase: %v", err)
	}
}

func TestChangePassphraseKeepsSecrets(t *testing.T) {
	v := newTestVault(t)
	if err := v.Put("claude", testClaude); err != nil {
		t.Fatal(err)
	}
	newPass := "golf hotel india juliet kilo lima"
	if err := v.ChangePassphrase(testPass, newPass); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Open(testPass); !errors.Is(err, ErrBadPassphrase) {
		t.Fatalf("old passphrase still opens the vault: %v", err)
	}
	id, err := v.Open(newPass)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := v.Get(id, "claude"); err != nil || got != testClaude {
		t.Fatalf("secret after passphrase change: %q %v", got, err)
	}
}

func TestSecretChecks(t *testing.T) {
	v := newTestVault(t)
	for _, tc := range []struct{ name, value string }{
		{"claude", "sk-ant-api03-wrong-kind-of-key"},
		{"claude", "sk-ant-oat01 has spaces in it"},
		{"claude", "sk-ant-oat01-line\nbreak"},
		{"anthropic", "sk-ant-oat01-wrong-kind-of-token"},
		{"openai", "short"},
		{"nonsense", "sk-whatever-123456"},
		{"mullvad", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="},
		{"mullvad", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAB=,10.64.1.2/32"},
		{"mullvad", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=,10.64.1.2/32,fc00::1/128,extra"},
		{"tailscale", "sk-not-a-tailscale-key"},
	} {
		if err := v.Put(tc.name, tc.value); err == nil {
			t.Errorf("Put(%q, %q) should fail", tc.name, tc.value)
		}
	}
	// A dummy all-zero key: the shapes pa-vpn reads, with and without IPv6.
	for _, value := range []string{
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=,10.64.1.2/32",
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=,10.64.1.2/32,fc00:bbbb:bbbb:bb01::1:2/128",
	} {
		if err := v.Put("mullvad", value); err != nil {
			t.Errorf("Put(mullvad, %q): %v", value, err)
		}
	}
	if err := v.Put("tailscale", "tskey-TESTONLY"); err != nil {
		t.Errorf("Put(tailscale): %v", err)
	}
	if err := v.Remove("openai"); err == nil {
		t.Error("removing a missing secret should fail")
	}
}

func TestNoVault(t *testing.T) {
	v := Vault{Dir: filepath.Join(t.TempDir(), "vault")}
	if _, err := v.Open(testPass); !errors.Is(err, ErrNoVault) {
		t.Fatalf("Open: %v", err)
	}
	if err := v.Put("claude", testClaude); !errors.Is(err, ErrNoVault) {
		t.Fatalf("Put: %v", err)
	}
}

func TestPassphrase(t *testing.T) {
	if n := len(wordlist()); n != 7776 {
		t.Fatalf("word list has %d words, want 7776", n)
	}
	p, err := NewPassphrase()
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.Fields(p)) != 6 {
		t.Fatalf("passphrase %q is not six words", p)
	}
	q, _ := NewPassphrase()
	if p == q {
		t.Fatal("two passphrases in a row are the same")
	}
	if normalizePassphrase("  a   b c ") != "a b c" {
		t.Fatal("normalizePassphrase")
	}
	if CheckOwnPassphrase("hunter2") == nil || CheckOwnPassphrase("one two three four") == nil {
		t.Fatal("weak passphrases pass the check")
	}
	if err := CheckOwnPassphrase("correct horse battery staple paperclip"); err != nil {
		t.Fatalf("a five-word passphrase fails: %v", err)
	}
}
