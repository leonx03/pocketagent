package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func init() { retryWait = 0 }

func TestCatalog(t *testing.T) {
	ms := Catalog()
	if len(ms) < 3 {
		t.Fatalf("only %d models", len(ms))
	}
	cpu := false
	for _, m := range ms {
		if m.Runs == "cpu" {
			cpu = true
		}
		if !strings.HasPrefix(m.URL(), "https://huggingface.co/") || !strings.Contains(m.URL(), "/resolve/"+m.Revision+"/") {
			t.Errorf("%s: URL %s is not pinned to its revision", m.ID, m.URL())
		}
		if m.License != "apache-2.0" && m.License != "mit" {
			t.Errorf("%s: license %s is not an open one this catalog accepts", m.ID, m.License)
		}
	}
	if !cpu {
		t.Error("no model for machines without a graphics card")
	}
}

func TestCatalogRejects(t *testing.T) {
	good := "x|a.gguf|" + strings.Repeat("a", 64) + "|10|org/repo|" + strings.Repeat("b", 40) + "|mit|cpu|A model"
	if _, err := ParseCatalog(good); err != nil {
		t.Fatalf("good line refused: %v", err)
	}
	for _, bad := range []string{
		"",
		strings.Replace(good, "|10|", "|0|", 1),
		strings.Replace(good, "a.gguf", "../a.gguf", 1),
		strings.Replace(good, "a.gguf", "a.bin", 1),
		strings.Replace(good, strings.Repeat("a", 64), strings.Repeat("a", 63), 1),
		strings.Replace(good, strings.Repeat("b", 40), "main", 1),
		strings.Replace(good, "org/repo", "org/../x", 1),
		strings.Replace(good, "|cpu|", "|gpu|", 1),
		strings.Replace(good, "x|", "X Y|", 1),
		good + "\n" + good,
		good + "|extra",
	} {
		if _, err := ParseCatalog(bad); err == nil {
			t.Errorf("accepted: %q", bad)
		}
	}
}

func TestAdvise(t *testing.T) {
	const mib = 1 << 20
	small := Model{ID: "s", Bytes: 3000 * mib, Runs: "cpu"}
	mid := Model{ID: "m", Bytes: 7000 * mib, Runs: "dense"}
	moe := Model{ID: "e", Bytes: 20000 * mib, Runs: "moe"}
	big := Model{ID: "b", Bytes: 19000 * mib, Runs: "dense"}
	for _, c := range []struct {
		m     Model
		mc    Machine
		level string
		ctx   int
	}{
		{small, Machine{GPU: "none", RAMMiB: 16384}, CPUOnly, 16384},
		{mid, Machine{GPU: "none", RAMMiB: 16384}, Slow, 16384},
		{big, Machine{GPU: "none", RAMMiB: 16384}, TooBig, 0},
		{small, Machine{GPU: "none"}, CPUOnly, 16384}, // RAM unknown: no verdict on size
		{mid, Machine{GPU: "discrete", GPUMiB: 12288, RAMMiB: 32768}, Fits, 32768},
		{mid, Machine{GPU: "discrete", GPUMiB: 8192, RAMMiB: 32768}, Partly, 16384},
		{mid, Machine{GPU: "discrete", GPUMiB: 9216, RAMMiB: 32768}, Tight, 16384},
		{moe, Machine{GPU: "discrete", GPUMiB: 24576, RAMMiB: 32768}, Fits, 32768},
		{moe, Machine{GPU: "discrete", GPUMiB: 12288, RAMMiB: 32768}, Partly, 16384},
		{moe, Machine{GPU: "discrete", GPUMiB: 8192, RAMMiB: 8192}, TooBig, 0},
		{big, Machine{GPU: "integrated", GPUMiB: 8192, RAMMiB: 16384}, TooBig, 0},
	} {
		a := Advise(c.m, c.mc)
		if a.Level != c.level || a.Ctx != c.ctx {
			t.Errorf("%s on %+v: %s/%d (%s), want %s/%d", c.m.ID, c.mc, a.Level, a.Ctx, a.Why, c.level, c.ctx)
		}
		if a.Why == "" {
			t.Errorf("%s on %+v: no reason given", c.m.ID, c.mc)
		}
	}
	if a := Advise(mid, Machine{GPU: "integrated", GPUMiB: 12288, RAMMiB: 32768}); !strings.Contains(a.Why, "shared") {
		t.Errorf("integrated graphics not called shared memory: %s", a.Why)
	}
}

// testModel serves body as a model file, honouring Range like Hugging Face's CDN.
func testModel(t *testing.T, body []byte) (Model, *httptest.Server, *int) {
	t.Helper()
	sum := sha256.Sum256(body)
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.ServeContent(w, r, "m.gguf", time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(srv.Close)
	m := Model{ID: "t", File: "t.gguf", SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(body))}
	return m, srv, &requests
}

func TestDownloadAndResume(t *testing.T) {
	body := bytes.Repeat([]byte("pocketagent "), 50000)
	m, srv, _ := testModel(t, body)
	data := t.TempDir()
	dir := modelsDir(data)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := modelState(data, m); got != stateMissing {
		t.Fatalf("state %s, want missing", got)
	}
	// A download that stopped halfway.
	part := filepath.Join(dir, m.File+".part")
	if err := os.WriteFile(part, body[:len(body)/3], 0o644); err != nil {
		t.Fatal(err)
	}
	if got := modelState(data, m); got != statePartial {
		t.Fatalf("state %s, want partial", got)
	}
	if err := downloadModel(srv.URL, part, m.Bytes, m.SHA256); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(part)
	if !bytes.Equal(got, body) {
		t.Fatal("resumed download differs from the file")
	}
	if err := os.Rename(part, filepath.Join(dir, m.File)); err != nil {
		t.Fatal(err)
	}
	if s := modelState(data, m); s != stateUnchecked {
		t.Fatalf("state %s, want unchecked before a check", s)
	}
	if err := verifyModel(data, m); err != nil {
		t.Fatal(err)
	}
	if s := modelState(data, m); s != stateReady {
		t.Fatalf("state %s, want ready", s)
	}
	sumFile, _ := os.ReadFile(filepath.Join(dir, m.File+".sha256"))
	if string(sumFile) != m.SHA256+"  "+m.File+"\n" {
		t.Errorf(".sha256 file: %q", sumFile)
	}
	// A changed file is no longer ready, and fails its check.
	f, _ := os.OpenFile(filepath.Join(dir, m.File), os.O_WRONLY, 0)
	f.WriteAt([]byte("X"), 10)
	f.Close()
	os.Chtimes(filepath.Join(dir, m.File), time.Now(), time.Now().Add(time.Hour))
	if s := modelState(data, m); s != stateUnchecked {
		t.Fatalf("state %s after a change, want unchecked", s)
	}
	if err := verifyModel(data, m); err == nil || !strings.Contains(err.Error(), "NOT match") {
		t.Fatalf("a changed file passed: %v", err)
	}
}

func TestDownloadWrongChecksum(t *testing.T) {
	m, srv, _ := testModel(t, []byte("not the model you are looking for"))
	part := filepath.Join(t.TempDir(), "x.part")
	err := downloadModel(srv.URL, part, m.Bytes, strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("wrong checksum accepted: %v", err)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Error("a download with the wrong checksum was kept")
	}
}

func TestDownloadServerError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	err := downloadModel(srv.URL, filepath.Join(t.TempDir(), "x.part"), 10, strings.Repeat("0", 64))
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("got %v, want the 404", err)
	}
}

func TestVerifyWrongSize(t *testing.T) {
	data := t.TempDir()
	m := Model{ID: "t", File: "t.gguf", SHA256: strings.Repeat("0", 64), Bytes: 100}
	os.MkdirAll(modelsDir(data), 0o755)
	os.WriteFile(filepath.Join(modelsDir(data), m.File), []byte("short"), 0o644)
	if err := verifyModel(data, m); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("got %v, want a size error", err)
	}
}

func TestListTSV(t *testing.T) {
	var b bytes.Buffer
	if err := listModels(&b, t.TempDir(), Machine{GPU: "discrete", GPUMiB: 16384, RAMMiB: 32768}, true, true); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(b.String()), "\n")
	if len(lines) != len(Catalog()) {
		t.Fatalf("%d lines for %d models", len(lines), len(Catalog()))
	}
	for _, l := range lines {
		f := strings.Split(l, "\t")
		if len(f) != 9 {
			t.Fatalf("%d fields: %q", len(f), l)
		}
		if f[7] != stateMissing {
			t.Errorf("state %q in an empty PA-DATA", f[7])
		}
		if f[4] == "" {
			t.Errorf("no advice: %q", l)
		}
	}
}

func TestCmdModelsFlags(t *testing.T) {
	data := t.TempDir()
	if err := cmdModels([]string{"--data", data, "list", "--gpu-mib", "8192", "--ram-mib=16384", "--tsv"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdModels([]string{"path", "nope", "--data", data}); err == nil {
		t.Error("an unknown model was accepted")
	}
	if err := cmdModels([]string{"list", "--gpu", "cuda"}); err == nil {
		t.Error("--gpu cuda was accepted")
	}
}
