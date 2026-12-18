// pocketagent-setup models: the local models on the stick's PA-DATA partition (work
// package D, decision 0008). The catalog is models.list; this file reads it, advises which
// model fits a machine, downloads a model and checks it against its SHA-256.
package main

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

//go:embed models.list
var modelsList string

// Model is one line of models.list.
type Model struct {
	ID       string
	File     string
	SHA256   string
	Bytes    int64
	Repo     string
	Revision string
	License  string
	Runs     string // cpu, moe or dense
	Label    string
}

// URL is the download address, pinned to the revision.
func (m Model) URL() string {
	return "https://huggingface.co/" + m.Repo + "/resolve/" + m.Revision + "/" + m.File
}

var (
	modelID   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,39}$`)
	modelFile = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.gguf$`)
	hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hexCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)
	hfRepo    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// ParseCatalog reads models.list. Every field is checked, so a typo fails the tests rather
// than a download on someone's stick.
func ParseCatalog(text string) ([]Model, error) {
	var ms []Model
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 9 {
			return nil, fmt.Errorf("models.list line %d: %d fields, want 9", i+1, len(f))
		}
		n, err := strconv.ParseInt(f[3], 10, 64)
		m := Model{f[0], f[1], f[2], n, f[4], f[5], f[6], f[7], f[8]}
		switch {
		case err != nil || n <= 0:
			err = fmt.Errorf("size %q", f[3])
		case !modelID.MatchString(m.ID):
			err = fmt.Errorf("id %q", m.ID)
		case seen[m.ID]:
			err = fmt.Errorf("id %q twice", m.ID)
		case !modelFile.MatchString(m.File):
			err = fmt.Errorf("file %q", m.File)
		case !hexSHA256.MatchString(m.SHA256):
			err = fmt.Errorf("sha256 %q", m.SHA256)
		case !hfRepo.MatchString(m.Repo):
			err = fmt.Errorf("repository %q", m.Repo)
		case !hexCommit.MatchString(m.Revision):
			err = fmt.Errorf("revision %q: a full commit id", m.Revision)
		case m.Runs != "cpu" && m.Runs != "moe" && m.Runs != "dense":
			err = fmt.Errorf("runs %q", m.Runs)
		case m.Label == "" || strings.ContainsAny(m.Label, "\t"):
			err = errors.New("empty label")
		}
		if err != nil {
			return nil, fmt.Errorf("models.list line %d: bad %v", i+1, err)
		}
		seen[m.ID] = true
		ms = append(ms, m)
	}
	if len(ms) == 0 {
		return nil, errors.New("models.list holds no models")
	}
	return ms, nil
}

// Catalog is the built-in models.list.
func Catalog() []Model {
	ms, err := ParseCatalog(modelsList)
	if err != nil {
		panic(err) // the tests parse it; a build with a broken catalog never ships
	}
	return ms
}

func findModel(id string) (Model, error) {
	for _, m := range Catalog() {
		if m.ID == id {
			return m, nil
		}
	}
	var ids []string
	for _, m := range Catalog() {
		ids = append(ids, m.ID)
	}
	return Model{}, fmt.Errorf("no model %q; the models are: %s", id, strings.Join(ids, ", "))
}

// Machine is what the advice is based on: the graphics card's memory as llama.cpp's
// Vulkan backend reports it (pa-model gpus on the stick), and the machine's RAM.
type Machine struct {
	GPU     string // discrete, integrated, or none
	GPUMiB  int64
	RAMMiB  int64
	GPUName string
}

// Advice levels, from best to worst.
const (
	Fits    = "fits"    // all of it on the card, with a 32K context
	Tight   = "tight"   // on the card with a 16K context
	Partly  = "partly"  // part of it runs on the CPU: slower
	CPUOnly = "cpu"     // no card, and the model is small enough for the CPU
	Slow    = "slow"    // no card: it works, but slowly
	TooBig  = "too-big" // does not fit card and RAM together
)

// Advice for one model on one machine. Ctx is the context to start llama-server with.
type Advice struct {
	Level string
	Ctx   int
	Why   string
}

// The margins are estimates, on the safe side: the KV cache for the context, llama.cpp's
// compute buffers, and the 1 GiB that llama-server's --fit leaves free on the card. Models
// with sliding-window or hybrid attention (gpt-oss, Qwen3.6) need less. llama-server's
// --fit does the exact sum when it loads; this only sorts the list.
const (
	margin32K = 3072 // MiB on top of the file for a 32K context
	margin16K = 1792 // MiB for 16K
	ramKeep   = 3072 // MiB of RAM the live system and the agent keep for themselves
)

// Advise says whether m fits the machine, and with which context.
func Advise(m Model, mc Machine) Advice {
	file := (m.Bytes + 1<<20 - 1) >> 20
	ramFree := mc.RAMMiB - ramKeep
	if mc.GPU == "none" || mc.GPUMiB <= 0 {
		switch {
		case mc.RAMMiB > 0 && file+margin16K > ramFree:
			return Advice{TooBig, 0, fmt.Sprintf("needs about %s of RAM, the machine has %s", memGB(file+margin16K+ramKeep), memGB(mc.RAMMiB))}
		case m.Runs == "cpu":
			return Advice{CPUOnly, 16384, "small enough for the CPU alone"}
		case m.Runs == "moe":
			return Advice{Slow, 16384, "no graphics card: runs on the CPU, slowly"}
		default:
			return Advice{Slow, 16384, "no graphics card: runs on the CPU, very slowly"}
		}
	}
	card, pool := "the card", mc.GPUMiB+ramFree
	if mc.GPU == "integrated" {
		// Integrated graphics memory is part of the RAM, not added to it.
		card, pool = "the graphics memory shared with RAM", ramFree
	}
	switch {
	case file+margin32K <= mc.GPUMiB:
		return Advice{Fits, 32768, fmt.Sprintf("fits in %s (%s) with room for a long context", card, memGB(mc.GPUMiB))}
	case file+margin16K <= mc.GPUMiB:
		return Advice{Tight, 16384, fmt.Sprintf("fits in %s (%s) with a shorter context", card, memGB(mc.GPUMiB))}
	case mc.RAMMiB > 0 && file+margin16K > pool:
		return Advice{TooBig, 0, fmt.Sprintf("needs about %s, the machine has %s for it", memGB(file+margin16K), memGB(pool))}
	case m.Runs == "moe":
		return Advice{Partly, 16384, fmt.Sprintf("too big for %s (%s): part runs on the CPU, slower but usable", card, memGB(mc.GPUMiB))}
	default:
		return Advice{Partly, 16384, fmt.Sprintf("too big for %s (%s): part runs on the CPU, slowly", card, memGB(mc.GPUMiB))}
	}
}

// memGB prints MiB as GB with one decimal, as people read memory sizes.
func memGB(mib int64) string {
	return fmt.Sprintf("%.1f GB", float64(mib)/1024)
}
