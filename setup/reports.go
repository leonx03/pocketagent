package main

// Reports on the stick (decision 0002): what an agent writes to ~/work/reports on the
// target machine is encrypted to the vault's public key as it is written, so it needs no
// passphrase, and lands next to the vault:
//
//	reports/NAME.age    one report, encrypted; NAME is the report's own file name
//
// At home, `pocketagent-setup reports` decrypts them into a folder with the passphrase.
//
// Report names repeat (2026-12-18-inventory.md on two machines the same day), so a report
// that is new in this session never replaces one already on the stick: it gets the next
// free name, NAME-2.md and so on. A state file in RAM remembers which name on the stick
// belongs to which report of this session, and what was sealed last, so a report that
// changes is sealed again under the same name and an unchanged one is not written at all.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"filippo.io/age"
)

// maxReport bounds a report: they are text, and the partition is 256 MiB.
const maxReport = 16 << 20

type sealedReport struct {
	Stick string `json:"stick"` // its file name on the stick, without .age
	Hash  string `json:"sha256"`
}

func (v Vault) reportsDir() string { return filepath.Join(filepath.Dir(v.Dir), "reports") }

// reportName: a plain file name, not hidden, that the stick's FAT32 can hold.
func reportName(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && len(name) <= 200 &&
		!strings.ContainsAny(name, `/\:*?"<>|`) && filepath.Base(name) == name
}

func readState(path string) (map[string]sealedReport, error) {
	state := map[string]sealedReport{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		// A damaged state file costs at most a report sealed twice, under a new name.
		return map[string]sealedReport{}, nil
	}
	return state, nil
}

// freeName returns name, or name-2, name-3 ... (before the extension) if a report of that
// name is already on the stick or taken in this session.
func (v Vault) freeName(name string, taken map[string]bool) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		n := name
		if i > 1 {
			n = stem + "-" + strconv.Itoa(i) + ext
		}
		if taken[n] {
			continue
		}
		if _, err := os.Stat(filepath.Join(v.reportsDir(), n+".age")); errors.Is(err, os.ErrNotExist) {
			return n
		}
	}
}

// SealReports encrypts every new or changed report in from to the stick. Reports are the
// regular files directly in from; hidden files, folders and links are skipped. Returns the
// names written on the stick. A file it cannot read is reported and retried next time.
func (v Vault) SealReports(from, statePath string) ([]string, error) {
	if !v.Exists() {
		return nil, ErrNoVault
	}
	state, err := readState(statePath)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, s := range state {
		taken[s.Stick] = true
	}
	var sealed []string
	var errs []error
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !reportName(name) {
			continue
		}
		data, err := readReport(filepath.Join(from, name))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		sum := digest(data)
		prev, known := state[name]
		if known && prev.Hash == sum {
			continue
		}
		target := prev.Stick
		if !known {
			target = v.freeName(name, taken)
		}
		if err := v.seal(filepath.Join(v.reportsDir(), target+".age"), data); err != nil {
			errs = append(errs, err)
			continue
		}
		taken[target] = true
		state[name] = sealedReport{Stick: target, Hash: sum}
		sealed = append(sealed, target)
	}
	if out, err := json.Marshal(state); err != nil {
		errs = append(errs, err)
	} else if err := os.MkdirAll(filepath.Dir(statePath), 0o700); err != nil {
		errs = append(errs, err)
	} else if err := writeFileAtomic(statePath, out); err != nil {
		errs = append(errs, err)
	}
	return sealed, errors.Join(errs...)
}

func readReport(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxReport+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxReport {
		return nil, fmt.Errorf("%s: larger than 16 MiB, not put on the stick", filepath.Base(path))
	}
	return data, nil
}

type StoredReport struct {
	Name     string // without .age
	Size     int64  // encrypted size
	Modified time.Time
}

// Reports lists the reports on the stick, newest first, without decrypting anything.
func (v Vault) Reports() ([]StoredReport, error) {
	entries, err := os.ReadDir(v.reportsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out []StoredReport
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".age")
		if !ok || !e.Type().IsRegular() || !reportName(name) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, StoredReport{Name: name, Size: info.Size(), Modified: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Modified.Equal(out[j].Modified) {
			return out[i].Modified.After(out[j].Modified)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// OpenReports decrypts every report on the stick into dir, with the passphrase. A report
// that will not decrypt is skipped and named in the error; the others are still written.
func (v Vault) OpenReports(passphrase, dir string) ([]string, error) {
	id, err := v.Open(passphrase)
	if err != nil {
		return nil, err
	}
	return v.openReports(id, dir)
}

func (v Vault) openReports(id age.Identity, dir string) ([]string, error) {
	list, err := v.Reports()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var done []string
	var errs []error
	for _, r := range list {
		data, err := open(id, filepath.Join(v.reportsDir(), r.Name+".age"), maxReport)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		p := filepath.Join(dir, r.Name)
		if err := writeFileAtomic(p, data); err != nil {
			errs = append(errs, err)
			continue
		}
		_ = os.Chtimes(p, r.Modified, r.Modified)
		done = append(done, r.Name)
	}
	return done, errors.Join(errs...)
}
