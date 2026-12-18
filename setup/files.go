package main

// Credential files: the sign-in an agent writes and refreshes itself, as opposed to a token
// in an environment variable (vault.go). On the stick they live in the agent's home folder,
// which is in RAM. The vault keeps a copy of each, one file per credential file:
//
//	vault/files/NAME.age    the file's bytes, encrypted to the vault's public key
//
// Unlock puts each one in the home folder and notes what it wrote in a session file in the
// unlock folder (RAM). Sync writes back each file the agent changed since: a refreshed token,
// or a first sign-in made on the stick. Lock syncs, then deletes the files from RAM.
// Without an unlock in this session nothing is written back: a sign-in made on a stick
// whose vault stayed locked (someone else's account, perhaps) never lands in the vault.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"filippo.io/age"
)

// Credential files the tool knows, relative to the home folder. Checked against each
// agent's docs and source; see docs/architecture.md, "The vault".
var credFiles = []struct {
	Name, Path, Agent string
}{
	{"claude", ".claude/.credentials.json", "Claude Code"},
	{"codex", ".codex/auth.json", "Codex CLI"},
	{"gemini", ".gemini/oauth_creds.json", "Gemini CLI"},
	{"gemini-accounts", ".gemini/google_accounts.json", "Gemini CLI"},
	{"opencode", ".local/share/opencode/auth.json", "opencode"},
}

// maxCredFile bounds what is read from the home folder and from the stick.
const maxCredFile = 1 << 20

// sessionFile, in the unlock folder, marks that the vault was unlocked in this session and
// holds the SHA-256 of each credential file as unlock wrote it.
const sessionFile = ".session.json"

var ErrNotUnlocked = errors.New("the vault was not unlocked in this session")

type session struct {
	Files map[string]string `json:"files"` // credential file name -> SHA-256 of what is in the vault
}

func credFile(name string) (path string, ok bool) {
	for _, f := range credFiles {
		if f.Name == name {
			return f.Path, true
		}
	}
	return "", false
}

func (v Vault) filesDir() string            { return filepath.Join(v.Dir, "files") }
func (v Vault) filePath(name string) string { return filepath.Join(v.filesDir(), name+".age") }
func sessionPath(dir string) string         { return filepath.Join(dir, sessionFile) }
func homePath(home, rel string) string      { return filepath.Join(home, filepath.FromSlash(rel)) }
func newSession() *session                  { return &session{Files: map[string]string{}} }

func (v Vault) hasFile(name string) bool {
	_, err := os.Stat(v.filePath(name))
	return err == nil
}

func digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// validCredFile: every known agent keeps its sign-in as JSON.
func validCredFile(data []byte) bool {
	return len(data) > 0 && len(data) <= maxCredFile && json.Valid(data)
}

func credFileError(name string) error {
	return fmt.Errorf("%s: not a credential file (expected JSON, at most 1 MiB)", name)
}

// FileNames lists the credential files in the vault, without decrypting anything.
func (v Vault) FileNames() []string {
	var names []string
	for _, f := range credFiles {
		if v.hasFile(f.Name) {
			names = append(names, f.Name)
		}
	}
	sort.Strings(names)
	return names
}

// PutFile stores a credential file, encrypted to the public key. No passphrase needed.
func (v Vault) PutFile(name string, data []byte) error {
	if _, ok := credFile(name); !ok {
		return fmt.Errorf("unknown credential file %q", name)
	}
	if !validCredFile(data) {
		return credFileError(name)
	}
	return v.seal(v.filePath(name), data)
}

func (v Vault) RemoveFile(name string) error {
	err := os.Remove(v.filePath(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// readHomeFile reads a credential file from the home folder: a regular file (not a link
// an agent could point elsewhere), at most maxCredFile. Missing: nil, nil.
func readHomeFile(home, rel string) ([]byte, error) {
	p := homePath(home, rel)
	st, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file; left alone", p)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxCredFile+1))
}

// restoreFiles decrypts the vault's credential files into the home folder. A file that is
// already there and differs (a sign-in made before the unlock) is kept: it is the newer
// one, and the next sync stores it. Returns what it wrote and the new session.
func (v Vault) restoreFiles(id age.Identity, home string) ([]string, *session, error) {
	s := newSession()
	var done []string
	for _, f := range credFiles {
		if !v.hasFile(f.Name) {
			continue
		}
		data, err := open(id, v.filePath(f.Name), maxCredFile)
		if err != nil {
			return done, s, err
		}
		if !validCredFile(data) {
			return done, s, credFileError(f.Name)
		}
		have, err := readHomeFile(home, f.Path)
		if err != nil {
			return done, s, err
		}
		s.Files[f.Name] = digest(data)
		if have != nil && digest(have) != digest(data) {
			fmt.Printf("Kept the %s sign-in already on this machine; it replaces the one in the vault at lock.\n", f.Agent)
			continue
		}
		p := homePath(home, f.Path)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return done, s, err
		}
		if err := writeFileAtomic(p, data); err != nil {
			return done, s, err
		}
		done = append(done, f.Name)
	}
	return done, s, nil
}

func writeSession(dir string, s *session) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeFileAtomic(sessionPath(dir), data)
}

func readSession(dir string) (*session, error) {
	data, err := os.ReadFile(sessionPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotUnlocked
	} else if err != nil {
		return nil, err
	}
	s := newSession()
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("the session file in %s is damaged: %w", dir, err)
	}
	if s.Files == nil {
		s.Files = map[string]string{}
	}
	return s, nil
}

// SyncFiles writes back every credential file in home that changed since unlock (or since
// the last sync), encrypted to the public key, and removes from the vault a file that unlock
// put in home and the agent has since deleted (it signed out). Needs the session file in
// dir; without it, ErrNotUnlocked and nothing is written. Returns what changed in the vault.
func (v Vault) SyncFiles(dir, home string) (saved, removed []string, err error) {
	s, err := readSession(dir)
	if err != nil {
		return nil, nil, err
	}
	var errs []error
	for _, f := range credFiles {
		data, err := readHomeFile(home, f.Path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if data == nil {
			if _, had := s.Files[f.Name]; had {
				if err := v.RemoveFile(f.Name); err != nil {
					errs = append(errs, err)
					continue
				}
				delete(s.Files, f.Name)
				removed = append(removed, f.Name)
			}
			continue
		}
		sum := digest(data)
		if s.Files[f.Name] == sum {
			continue
		}
		if !validCredFile(data) {
			// Half written by the agent, perhaps: the next sync tries again.
			errs = append(errs, credFileError(f.Name))
			continue
		}
		if err := v.PutFile(f.Name, data); err != nil {
			errs = append(errs, err)
			continue
		}
		s.Files[f.Name] = sum
		saved = append(saved, f.Name)
	}
	if err := writeSession(dir, s); err != nil {
		errs = append(errs, err)
	}
	return saved, removed, errors.Join(errs...)
}

// Wipe deletes the decrypted secrets in dir and, if the vault was unlocked in this
// session, the credential files in home. A sign-in made while the vault stayed locked is
// not the vault's, and is left alone. Returns the credential files it deleted.
func Wipe(dir, home string) ([]string, error) {
	var gone []string
	var errs []error
	if _, err := readSession(dir); err == nil && home != "" {
		for _, f := range credFiles {
			err := os.Remove(homePath(home, f.Path))
			if err == nil {
				gone = append(gone, f.Name)
			} else if !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		errs = append(errs, err)
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return gone, errors.Join(errs...)
}

func credAgents(names []string) string {
	var out []string
	for _, n := range names {
		for _, f := range credFiles {
			if f.Name == n && !strings.HasSuffix(n, "-accounts") {
				out = append(out, f.Agent)
			}
		}
	}
	return strings.Join(out, ", ")
}
