package main

// The vault on the stick's POCKETAGENT partition (docs/decisions/0002-encrypted-vault.md):
//
//	vault/identity.age        the vault key, a post-quantum hybrid age identity,
//	                          encrypted with the passphrase (scrypt)
//	vault/recipient.txt       its public key, not secret
//	vault/secrets/NAME.age    one secret per file, encrypted to the public key
//
// One file per secret, so a secret can be added or replaced with the public key alone,
// without the passphrase.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"filippo.io/age"
)

// workFactor is scrypt's log2(N) for the passphrase: 2^19, about 512 MiB of memory and a
// second or two on a modest laptop (docs/research-encryption.md, recommendation 2).
var workFactor = 19

// Secrets the tool knows, and the environment variable each agent reads it from.
var secretKinds = []struct {
	Name, Env, Help string
}{
	{"claude", "CLAUDE_CODE_OAUTH_TOKEN", "Claude Code: the token `claude setup-token` prints (sk-ant-oat01-...)"},
	{"anthropic", "ANTHROPIC_API_KEY", "an Anthropic API key (sk-ant-api03-...), for opencode"},
	{"openai", "OPENAI_API_KEY", "an OpenAI API key, for Codex CLI and opencode"},
	{"gemini", "GEMINI_API_KEY", "a Gemini API key, for Gemini CLI"},
	// For pa-vpn (decision 0005), not for an agent.
	{"mullvad", "MULLVAD_WIREGUARD", "the stick's Mullvad WireGuard key as PRIVATEKEY,ADDRESS: from a config file of mullvad.net's WireGuard generator, its PrivateKey, a comma, then its Address with no spaces"},
	{"tailscale", "TS_AUTHKEY", "a Tailscale auth key (tskey-auth-...): ephemeral and reusable, from the admin console's Keys page"},
}

func secretKind(name string) (env string, ok bool) {
	for _, k := range secretKinds {
		if k.Name == name {
			return k.Env, true
		}
	}
	return "", false
}

var (
	ErrNoVault       = errors.New("no vault on this stick")
	ErrVaultExists   = errors.New("there is already a vault on this stick")
	ErrBadPassphrase = errors.New("wrong passphrase")
)

// A secret value: one line of printable ASCII, no spaces. Keeps whatever lands in an
// environment variable or a file on the stick free of control characters.
var secretValue = regexp.MustCompile(`^[\x21-\x7e]+$`)

// The Mullvad secret: a WireGuard private key, its IPv4 address, and optionally its IPv6
// address, as Mullvad's config generator writes them (pa-vpn checks the same).
var mullvadValue = regexp.MustCompile(`^[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]=,([0-9]{1,3}\.){3}[0-9]{1,3}/[0-9]{1,2}(,[0-9A-Fa-f:]+/[0-9]{1,3})?$`)

func validSecret(s string) bool { return len(s) >= 8 && len(s) <= 4096 && secretValue.MatchString(s) }

func checkSecret(name, value string) error {
	if !validSecret(value) {
		return errors.New("that does not look like a token or key: expected one line of 8 or more printable characters, no spaces")
	}
	switch name {
	case "claude":
		if !strings.HasPrefix(value, "sk-ant-oat") {
			return errors.New("a Claude Code token from `claude setup-token` starts with sk-ant-oat")
		}
	case "anthropic":
		if !strings.HasPrefix(value, "sk-ant-api") {
			return errors.New("an Anthropic API key starts with sk-ant-api")
		}
	case "mullvad":
		if !mullvadValue.MatchString(value) {
			return errors.New("expected PRIVATEKEY,ADDRESS as in a Mullvad WireGuard config: the 44-character key, a comma, then 10.x.x.x/32 and optionally ,fc00:.../128")
		}
	case "tailscale":
		if !strings.HasPrefix(value, "tskey-") {
			return errors.New("a Tailscale auth key starts with tskey-")
		}
	}
	return nil
}

type Vault struct{ Dir string } // the vault/ folder on the stick

func (v Vault) identityPath() string  { return filepath.Join(v.Dir, "identity.age") }
func (v Vault) recipientPath() string { return filepath.Join(v.Dir, "recipient.txt") }
func (v Vault) secretsDir() string    { return filepath.Join(v.Dir, "secrets") }
func (v Vault) secretPath(name string) string {
	return filepath.Join(v.secretsDir(), name+".age")
}

func (v Vault) Exists() bool {
	_, err := os.Stat(v.identityPath())
	return err == nil
}

// Create makes a new vault key and stores it encrypted with the passphrase.
func (v Vault) Create(passphrase string) error {
	if v.Exists() {
		return ErrVaultExists
	}
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(v.secretsDir(), 0o700); err != nil {
		return err
	}
	if err := v.writeIdentity(id, passphrase); err != nil {
		return err
	}
	return writeFileAtomic(v.recipientPath(), []byte(id.Recipient().String()+"\n"))
}

func (v Vault) writeIdentity(id *age.HybridIdentity, passphrase string) error {
	r, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return err
	}
	r.SetWorkFactor(workFactor)
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, r)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, id.String()+"\n"); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return writeFileAtomic(v.identityPath(), buf.Bytes())
}

// Open decrypts the vault key with the passphrase.
func (v Vault) Open(passphrase string) (*age.HybridIdentity, error) {
	data, err := os.ReadFile(v.identityPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoVault
	} else if err != nil {
		return nil, err
	}
	sid, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, err
	}
	sid.SetMaxWorkFactor(22)
	r, err := age.Decrypt(bytes.NewReader(data), sid)
	if err != nil {
		var noMatch *age.NoIdentityMatchError
		if errors.As(err, &noMatch) {
			return nil, ErrBadPassphrase
		}
		return nil, err
	}
	plain, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	id, err := age.ParseHybridIdentity(strings.TrimSpace(string(plain)))
	if err != nil {
		return nil, fmt.Errorf("the vault key is damaged: %w", err)
	}
	return id, nil
}

// ChangePassphrase re-encrypts the vault key; the secrets stay as they are.
func (v Vault) ChangePassphrase(oldPass, newPass string) error {
	id, err := v.Open(oldPass)
	if err != nil {
		return err
	}
	return v.writeIdentity(id, newPass)
}

func (v Vault) recipient() (*age.HybridRecipient, error) {
	data, err := os.ReadFile(v.recipientPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoVault
	} else if err != nil {
		return nil, err
	}
	return age.ParseHybridRecipient(strings.TrimSpace(string(data)))
}

// Put stores a secret, encrypted to the vault's public key. No passphrase needed.
func (v Vault) Put(name, value string) error {
	if _, ok := secretKind(name); !ok {
		return fmt.Errorf("unknown secret %q", name)
	}
	if err := checkSecret(name, value); err != nil {
		return err
	}
	return v.seal(v.secretPath(name), []byte(value))
}

// seal encrypts data to the vault's public key and writes it to path, atomically.
func (v Vault) seal(path string, data []byte) error {
	rcpt, err := v.recipient()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, rcpt)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(path, buf.Bytes())
}

// open decrypts a file sealed to the vault with the opened vault key.
func open(id age.Identity, path string, limit int64) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r, err := age.Decrypt(bytes.NewReader(data), id)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	plain, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if int64(len(plain)) > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", filepath.Base(path), limit)
	}
	return plain, nil
}

func (v Vault) Remove(name string) error {
	err := os.Remove(v.secretPath(name))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no secret %q in the vault", name)
	}
	return err
}

// Names lists the stored secrets, without decrypting anything.
func (v Vault) Names() ([]string, error) {
	entries, err := os.ReadDir(v.secretsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if n, ok := strings.CutSuffix(e.Name(), ".age"); ok && !e.IsDir() {
			if _, known := secretKind(n); known {
				names = append(names, n)
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

// Get decrypts one secret with the opened vault key.
func (v Vault) Get(id *age.HybridIdentity, name string) (string, error) {
	plain, err := open(id, v.secretPath(name), 4096)
	if err != nil {
		return "", err
	}
	value := string(plain)
	if !validSecret(value) {
		return "", fmt.Errorf("%s: the stored value is not a single line", name)
	}
	return value, nil
}

// Unlock decrypts every secret into dir (meant to be in RAM), one file per secret named
// after its environment variable, mode 0600 in a 0700 folder. With home, it also puts the
// stored credential files there (files.go). It marks the session as unlocked in dir, so
// that refreshed sign-ins are written back. Returns the names of what it unlocked.
func (v Vault) Unlock(passphrase, dir, home string) ([]string, error) {
	id, err := v.Open(passphrase)
	if err != nil {
		return nil, err
	}
	names, err := v.Names()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	var done []string
	for _, n := range names {
		value, err := v.Get(id, n)
		if err != nil {
			return done, err
		}
		env, _ := secretKind(n)
		if err := writeFileAtomic(filepath.Join(dir, env), []byte(value)); err != nil {
			return done, err
		}
		done = append(done, n)
	}
	s := newSession()
	if home != "" {
		var files []string
		files, s, err = v.restoreFiles(id, home)
		for _, f := range files {
			done = append(done, f+" (sign-in file)")
		}
		if err != nil {
			return done, err
		}
	}
	return done, writeSession(dir, s)
}

// writeFileAtomic writes to a temporary file next to path and renames it, so a stick
// pulled out mid-write leaves the old file, not half a new one.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil && !isWindows() {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
