package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Shaped like an agent's credential file, valid nowhere.
const (
	testCred      = `{"claudeAiOauth":{"accessToken":"TESTONLY-access-0","refreshToken":"TESTONLY-refresh-0"}}`
	testCredFresh = `{"claudeAiOauth":{"accessToken":"TESTONLY-access-1","refreshToken":"TESTONLY-refresh-1"}}`
)

func writeHome(t *testing.T, home, rel, data string) {
	t.Helper()
	p := homePath(home, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readVaultFile(t *testing.T, v Vault, name string) string {
	t.Helper()
	id, err := v.Open(testPass)
	if err != nil {
		t.Fatal(err)
	}
	data, err := open(id, v.filePath(name), maxCredFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const claudeCred = ".claude/.credentials.json"

func TestUnlockRestoresCredentialFiles(t *testing.T) {
	v := newTestVault(t)
	if err := v.PutFile("claude", []byte(testCred)); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(v.filePath("claude"))
	if strings.Contains(string(raw), "TESTONLY") {
		t.Fatal("the credential file is stored in plain text")
	}
	dir, home := t.TempDir(), t.TempDir()
	got, err := v.Unlock(testPass, dir, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "claude") {
		t.Fatalf("Unlock returned %v", got)
	}
	data, err := os.ReadFile(homePath(home, claudeCred))
	if err != nil || string(data) != testCred {
		t.Fatalf("credential file in home: %q %v", data, err)
	}
	if !isWindows() {
		st, _ := os.Stat(homePath(home, claudeCred))
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("credential file mode %v, want 0600", st.Mode().Perm())
		}
	}
	if v.FileNames()[0] != "claude" {
		t.Fatalf("FileNames: %v", v.FileNames())
	}
}

func TestSyncWritesBackOnlyWhatChanged(t *testing.T) {
	v := newTestVault(t)
	if err := v.PutFile("claude", []byte(testCred)); err != nil {
		t.Fatal(err)
	}
	dir, home := t.TempDir(), t.TempDir()
	if _, err := v.Unlock(testPass, dir, home); err != nil {
		t.Fatal(err)
	}

	// Nothing changed: nothing written.
	before, _ := os.Stat(v.filePath("claude"))
	saved, removed, err := v.SyncFiles(dir, home)
	if err != nil || len(saved)+len(removed) != 0 {
		t.Fatalf("sync without changes: %v %v %v", saved, removed, err)
	}
	after, _ := os.Stat(v.filePath("claude"))
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("an unchanged credential file was written again")
	}

	// The agent refreshed its token, and Codex was signed in on the stick.
	writeHome(t, home, claudeCred, testCredFresh)
	writeHome(t, home, ".codex/auth.json", `{"tokens":{"refresh_token":"TESTONLY"}}`)
	saved, _, err = v.SyncFiles(dir, home)
	if err != nil || strings.Join(saved, ",") != "claude,codex" {
		t.Fatalf("sync after a refresh: %v %v", saved, err)
	}
	if got := readVaultFile(t, v, "claude"); got != testCredFresh {
		t.Fatalf("vault holds %q, want the refreshed file", got)
	}
	if saved, _, _ := v.SyncFiles(dir, home); len(saved) != 0 {
		t.Fatalf("a second sync wrote %v again", saved)
	}

	// Half-written JSON is not stored; the next sync tries again.
	writeHome(t, home, claudeCred, `{"claudeAiOauth":`)
	if _, _, err := v.SyncFiles(dir, home); err == nil {
		t.Fatal("sync stored a damaged credential file")
	}
	if got := readVaultFile(t, v, "claude"); got != testCredFresh {
		t.Fatal("a damaged file replaced the good one")
	}
	writeHome(t, home, claudeCred, testCredFresh)

	// Signed out: the file is gone from home, so from the vault too.
	os.Remove(homePath(home, ".codex/auth.json"))
	_, removed, err = v.SyncFiles(dir, home)
	if err != nil || strings.Join(removed, ",") != "codex" || v.hasFile("codex") {
		t.Fatalf("sign-out: removed %v, err %v, still there %v", removed, err, v.hasFile("codex"))
	}
}

func TestSyncNeedsAnUnlockedSession(t *testing.T) {
	v := newTestVault(t)
	dir, home := t.TempDir(), t.TempDir()
	writeHome(t, home, claudeCred, testCred)
	if _, _, err := v.SyncFiles(dir, home); !errors.Is(err, ErrNotUnlocked) {
		t.Fatalf("sync on a locked vault: %v", err)
	}
	if v.hasFile("claude") {
		t.Fatal("a sign-in made while the vault was locked went into the vault")
	}
	// Lock on a locked vault leaves that sign-in alone.
	if gone, err := Wipe(dir, home); err != nil || len(gone) != 0 {
		t.Fatalf("Wipe: %v %v", gone, err)
	}
	if _, err := os.Stat(homePath(home, claudeCred)); err != nil {
		t.Fatal("Wipe removed a sign-in that is not the vault's")
	}
}

func TestUnlockKeepsANewerSignIn(t *testing.T) {
	v := newTestVault(t)
	if err := v.PutFile("claude", []byte(testCred)); err != nil {
		t.Fatal(err)
	}
	dir, home := t.TempDir(), t.TempDir()
	writeHome(t, home, claudeCred, testCredFresh)
	if _, err := v.Unlock(testPass, dir, home); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(homePath(home, claudeCred))
	if string(data) != testCredFresh {
		t.Fatal("unlock replaced the sign-in already on the machine")
	}
	if saved, _, _ := v.SyncFiles(dir, home); len(saved) != 1 {
		t.Fatalf("the newer sign-in was not saved at the next sync: %v", saved)
	}
}

func TestWipeAfterUnlock(t *testing.T) {
	v := newTestVault(t)
	if err := v.Put("claude", testClaude); err != nil {
		t.Fatal(err)
	}
	if err := v.PutFile("claude", []byte(testCred)); err != nil {
		t.Fatal(err)
	}
	dir, home := t.TempDir(), t.TempDir()
	if _, err := v.Unlock(testPass, dir, home); err != nil {
		t.Fatal(err)
	}
	gone, err := Wipe(dir, home)
	if err != nil || strings.Join(gone, ",") != "claude" {
		t.Fatalf("Wipe: %v %v", gone, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("left in the unlock folder: %v", left)
	}
	if _, err := os.Stat(homePath(home, claudeCred)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the credential file is still in home")
	}
}

func TestCredentialFileChecks(t *testing.T) {
	v := newTestVault(t)
	if err := v.PutFile("claude", []byte("not json")); err == nil {
		t.Error("PutFile stored something that is not JSON")
	}
	if err := v.PutFile("nonsense", []byte(testCred)); err == nil {
		t.Error("PutFile stored an unknown credential file")
	}
	if isWindows() {
		return
	}
	// A link in home is not followed: an agent could point it anywhere.
	dir, home := t.TempDir(), t.TempDir()
	if _, err := v.Unlock(testPass, dir, home); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	os.WriteFile(target, []byte(testCred), 0o600)
	os.MkdirAll(filepath.Dir(homePath(home, claudeCred)), 0o700)
	if err := os.Symlink(target, homePath(home, claudeCred)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.SyncFiles(dir, home); err == nil || v.hasFile("claude") {
		t.Fatal("sync followed a link")
	}
}
