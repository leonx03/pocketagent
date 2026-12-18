// The models command: list with advice, download, verify. See models.go.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"
)

const modelsUsage = `pocketagent-setup models: local models on the stick's PA-DATA drive (decision 0008)

  pocketagent-setup models                 the models, which are on the stick, and advice
  pocketagent-setup models get ID          download one to PA-DATA, checked by its SHA-256
  pocketagent-setup models verify ID|all   check models already on PA-DATA against their SHA-256
  pocketagent-setup models path ID         print the model file's path (for pa-model)

Options (after the command):
  --data DIR      the PA-DATA drive (default: found by its label)
  --gpu-mib N     the graphics card's memory in MiB, for the advice (0: no card)
  --gpu KIND      discrete or integrated (default discrete)
  --ram-mib N     the machine's memory in MiB, for the advice
  --tsv           tab-separated output, for scripts

On the stick, "Local model" in the menu (pa-model) does all of this for you.
`

// cmdModels runs before the global flags are parsed: it has flags of its own.
func cmdModels(args []string) error {
	fs := flag.NewFlagSet("models", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	data := fs.String("data", "", "")
	gpuMiB := fs.Int64("gpu-mib", -1, "")
	gpuKind := fs.String("gpu", "discrete", "")
	ramMiB := fs.Int64("ram-mib", 0, "")
	tsv := fs.Bool("tsv", false, "")
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			fmt.Fprint(os.Stderr, modelsUsage)
			return err
		}
		args = fs.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	cmd := "list"
	if len(rest) > 0 {
		cmd, rest = rest[0], rest[1:]
	}
	if cmd == "help" {
		fmt.Print(modelsUsage)
		return nil
	}
	if *gpuKind != "discrete" && *gpuKind != "integrated" {
		return fmt.Errorf("--gpu is discrete or integrated, not %q", *gpuKind)
	}

	dir := *data
	if dir == "" {
		dir = findData()
	}
	switch cmd {
	case "list":
		if len(rest) != 0 {
			return errors.New("usage: pocketagent-setup models")
		}
		mc := Machine{GPU: *gpuKind, GPUMiB: *gpuMiB, RAMMiB: *ramMiB}
		if *gpuMiB == 0 {
			mc.GPU = "none"
		}
		return listModels(os.Stdout, dir, mc, *gpuMiB >= 0, *tsv)
	case "get", "verify", "path":
		if len(rest) != 1 {
			return fmt.Errorf("usage: pocketagent-setup models %s ID", cmd)
		}
		if dir == "" {
			return errors.New("cannot find the PA-DATA drive: plug in the stick, prepare its free space first (pocketagent-setup layout), or pass --data DRIVE")
		}
		if cmd == "verify" && rest[0] == "all" {
			return verifyAll(dir)
		}
		m, err := findModel(rest[0])
		if err != nil {
			return err
		}
		switch cmd {
		case "get":
			return getModel(dir, m)
		case "verify":
			return verifyModel(dir, m)
		default:
			fmt.Println(filepath.Join(modelsDir(dir), m.File))
			return nil
		}
	default:
		fmt.Fprint(os.Stderr, modelsUsage)
		return fmt.Errorf("unknown models command %q", cmd)
	}
}

func modelsDir(data string) string { return filepath.Join(data, "models") }

// The state of a model on PA-DATA.
const (
	stateMissing   = "missing"   // not there
	statePartial   = "partial"   // a download that stopped; get resumes it
	stateUnchecked = "unchecked" // there, but not checked since it was written
	stateReady     = "ready"     // there and checked
)

// verifiedPath records a passed check: size and modification time, so the next load of an
// unchanged file does not read 20 GB from the stick again.
func verifiedPath(data string, m Model) string {
	return filepath.Join(modelsDir(data), m.File+".verified")
}

func verifiedRecord(m Model, fi os.FileInfo) string {
	return fmt.Sprintf("%s %d %d\n", m.SHA256, fi.Size(), fi.ModTime().Unix())
}

func modelState(data string, m Model) string {
	if data == "" {
		return stateMissing
	}
	path := filepath.Join(modelsDir(data), m.File)
	fi, err := os.Stat(path)
	if err != nil {
		if _, err := os.Stat(path + ".part"); err == nil {
			return statePartial
		}
		return stateMissing
	}
	rec, err := os.ReadFile(verifiedPath(data, m))
	if err == nil && string(rec) == verifiedRecord(m, fi) {
		return stateReady
	}
	return stateUnchecked
}

func listModels(w io.Writer, data string, mc Machine, advise, tsv bool) error {
	for _, m := range Catalog() {
		state := modelState(data, m)
		a := Advice{}
		if advise {
			a = Advise(m, mc)
		}
		if tsv {
			fmt.Fprintf(w, "%s\t%s\t%.1f\t%s\t%s\t%d\t%s\t%s\t%s\n", m.ID, m.File,
				float64(m.Bytes)/1e9, m.Runs, a.Level, a.Ctx, a.Why, state, m.Label)
			continue
		}
		fmt.Fprintf(w, "%-16s %5.1f GB  %-9s %s\n", m.ID, float64(m.Bytes)/1e9, state, m.Label)
		if advise {
			fmt.Fprintf(w, "%-16s           %-9s %s\n", "", a.Level, a.Why)
		}
	}
	if tsv {
		return nil
	}
	if data == "" {
		fmt.Fprintln(w, "\nPA-DATA was not found, so every model shows as missing. Pass --data DRIVE.")
	} else {
		fmt.Fprintf(w, "\nModels live in %s. Download one: pocketagent-setup models get ID\n", modelsDir(data))
	}
	return nil
}

// getModel downloads m to PA-DATA/models, resuming a stopped download, and keeps it only if
// its SHA-256 matches the catalog.
func getModel(data string, m Model) error {
	dir := modelsDir(data)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	final := filepath.Join(dir, m.File)
	if modelState(data, m) == stateReady {
		fmt.Printf("%s is already on the stick and checked: %s\n", m.ID, final)
		return nil
	}
	if _, err := os.Stat(final); err == nil {
		fmt.Printf("%s is on the stick but not checked yet; checking it.\n", m.ID)
		if err := verifyModel(data, m); err == nil {
			return nil
		}
		fmt.Println("Downloading it again.")
		if err := os.Remove(final); err != nil {
			return err
		}
	}
	fmt.Printf("Downloading %s (%.1f GB) from %s\n", m.ID, float64(m.Bytes)/1e9, m.URL())
	fmt.Printf("License: %s. To %s\n", m.License, final)
	part := final + ".part"
	if err := downloadModel(m.URL(), part, m.Bytes, m.SHA256); err != nil {
		return err
	}
	if err := os.Rename(part, final); err != nil {
		return err
	}
	if err := writeChecksumFiles(data, m); err != nil {
		return err
	}
	fmt.Printf("%s is on the stick and its SHA-256 matches.\n", m.ID)
	return nil
}

// writeChecksumFiles: NAME.gguf.sha256 in sha256sum's format, for a check by hand, and the
// record that the file passed.
func writeChecksumFiles(data string, m Model) error {
	final := filepath.Join(modelsDir(data), m.File)
	fi, err := os.Stat(final)
	if err != nil {
		return err
	}
	if err := os.WriteFile(final+".sha256", []byte(m.SHA256+"  "+m.File+"\n"), 0o644); err != nil {
		return err
	}
	return os.WriteFile(verifiedPath(data, m), []byte(verifiedRecord(m, fi)), 0o644)
}

// retryWait is the pause before a new try; a stopped download waits longer each time.
var retryWait = 5 * time.Second

// errFinal is an answer that another try will not change, such as 404.
type errFinal struct{ error }

var httpClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	TLSHandshakeTimeout:   30 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
}}

// downloadModel fetches url into part, continuing where an earlier attempt stopped, and checks
// the whole file against want. A file that does not match is deleted.
func downloadModel(url, part string, size int64, want string) error {
	h := sha256.New()
	var have int64
	if f, err := os.Open(part); err == nil {
		fmt.Println("Continuing an earlier download; reading what is there first.")
		have, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		if have > size {
			have = 0
			h.Reset()
		}
	}
	for attempt := 1; ; attempt++ {
		n, err := fetch(url, part, have, size, h)
		have += n
		if err == nil {
			break
		}
		var final errFinal
		if errors.As(err, &final) || attempt >= 5 || n == 0 && attempt >= 3 {
			return fmt.Errorf("download stopped at %.1f of %.1f GB: %w; run the same command again to continue", float64(have)/1e9, float64(size)/1e9, err)
		}
		fmt.Printf("\nThe download stopped (%v); trying again.\n", err)
		time.Sleep(time.Duration(attempt) * retryWait)
	}
	if have != size {
		return fmt.Errorf("got %d bytes, want %d; run the same command again", have, size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(part)
		return fmt.Errorf("the download does not match its SHA-256 (got %s, want %s) and was deleted", got, want)
	}
	return nil
}

// fetch appends bytes from offset have to part, feeding them to h. It returns how many it
// wrote.
func fetch(url, part string, have, size int64, h hash.Hash) (int64, error) {
	if have == size {
		return 0, nil
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "pocketagent-setup/"+version)
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	switch {
	case have > 0 && resp.StatusCode == http.StatusPartialContent:
	case resp.StatusCode == http.StatusOK:
		if have > 0 {
			return 0, errFinal{errors.New("the server cannot continue a download; delete " + part + " and start again")}
		}
		flags |= os.O_TRUNC
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		return 0, errFinal{fmt.Errorf("the server answered %s", resp.Status)}
	default:
		return 0, fmt.Errorf("the server answered %s", resp.Status)
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return 0, err
	}
	p := &progress{total: size, done: have}
	n, err := io.Copy(io.MultiWriter(f, h, p), resp.Body)
	p.finish()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return n, err
}

// progress prints how far a download or a check is, every few seconds.
type progress struct {
	total, done int64
	last        time.Time
	shown       bool
}

func (p *progress) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if time.Since(p.last) >= 3*time.Second {
		p.last = time.Now()
		p.shown = true
		end := "\n"
		if term.IsTerminal(int(os.Stdout.Fd())) {
			end = "\r"
		}
		fmt.Printf("  %5.1f of %.1f GB (%d%%)%s", float64(p.done)/1e9, float64(p.total)/1e9, p.done*100/max(p.total, 1), end)
	}
	return len(b), nil
}

func (p *progress) finish() {
	if p.shown {
		fmt.Println()
	}
}

// verifyModel reads the whole file and compares its SHA-256 with the catalog.
func verifyModel(data string, m Model) error {
	path := filepath.Join(modelsDir(data), m.File)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is not on the stick (%s); download it with: pocketagent-setup models get %s", m.ID, path, m.ID)
		}
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() != m.Bytes {
		return fmt.Errorf("%s has %d bytes, want %d: an unfinished copy? Delete it and download again", path, fi.Size(), m.Bytes)
	}
	fmt.Printf("Checking %s (%.1f GB) against its SHA-256; this reads the whole file.\n", m.ID, float64(m.Bytes)/1e9)
	h := sha256.New()
	p := &progress{total: m.Bytes}
	_, err = io.Copy(io.MultiWriter(h, p), f)
	p.finish()
	if err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != m.SHA256 {
		os.Remove(verifiedPath(data, m))
		return fmt.Errorf("%s does NOT match its SHA-256 (got %s, want %s): delete it and download it again", path, got, m.SHA256)
	}
	if err := writeChecksumFiles(data, m); err != nil {
		return err
	}
	fmt.Printf("%s: SHA-256 ok.\n", m.ID)
	return nil
}

func verifyAll(data string) error {
	failed, found := 0, 0
	for _, m := range Catalog() {
		if modelState(data, m) == stateMissing || modelState(data, m) == statePartial {
			continue
		}
		found++
		if err := verifyModel(data, m); err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed++
		}
	}
	switch {
	case found == 0:
		fmt.Println("No models on the stick yet.")
	case failed > 0:
		return fmt.Errorf("%d of %d models failed the check", failed, found)
	}
	return nil
}

// dataCandidates are the places PA-DATA is mounted on Linux and macOS, and on the stick.
func dataCandidates() []string {
	user := os.Getenv("SUDO_USER")
	if user == "" {
		user = os.Getenv("USER")
	}
	c := []string{"/run/pocketagent/data", "/Volumes/" + dataLabel}
	if user != "" {
		c = append(c, "/media/"+user+"/"+dataLabel, "/run/media/"+user+"/"+dataLabel)
	}
	return append(c, "/media/"+dataLabel, "/mnt/"+dataLabel)
}

// dataLabel is PA-DATA's volume label (decision 0003).
const dataLabel = "PA-DATA"

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func firstDir(cands []string) string {
	for _, c := range cands {
		if c != "" && isDir(c) && !strings.HasSuffix(c, "/") {
			return c
		}
	}
	return ""
}
