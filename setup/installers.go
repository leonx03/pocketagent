// Installers on the stick (decision 0007): find the current release of each installer at
// its official source, download it into PA-DATA/isos, verify it, and copy it into an
// installer slot of the stick layout (decision 0003) so it boots with its own signed boot
// loader.
//
// This file is the pure part: the catalog, finding a release, checksums, signatures and
// what a slot holds. Downloading is in installers_fetch.go, the command in
// installers_cmd.go, mounting per operating system in installers_{linux,windows,darwin}.go.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// The projects' own signing keys, as published by them (docs/decisions/0007-installers.md
// lists where each fingerprint was checked). Public keys, not secrets.
//
//go:embed keys/*.asc
var keyFiles embed.FS

// signingKeys is where checkSignature finds keys/NAME; tests replace it.
var signingKeys fs.ReadFileFS = keyFiles

// Source is where the catalog looks. Tests point it at a local server.
type Source struct {
	Ubuntu     string // releases.ubuntu.com
	Debian     string // cdimage.debian.org/debian-cd
	OmarchyAPI string // the latest release of Omarchy on GitHub
	OmarchyISO string // iso.omarchy.org
}

var officialSource = Source{
	Ubuntu:     "https://releases.ubuntu.com",
	Debian:     "https://cdimage.debian.org/debian-cd",
	OmarchyAPI: "https://api.github.com/repos/omacom/omarchy/releases/latest",
	OmarchyISO: "https://iso.omarchy.org",
}

// Installer is one entry of the catalog.
type Installer struct {
	Name     string
	Title    string
	Home     string   // the project's download page, for the person
	Editions []string // the first is the default
	Windows  bool     // goes into PA-WINDOWS; the others into a PA-LINUX slot
	// SecureBoot is what the project says: does its installer boot with Secure Boot on?
	// The boot loader actually copied into the slot is checked too (efiSigners).
	SecureBoot bool
	// Resolve finds the current release at the official source. Nil: the person
	// downloads the ISO and hands it to `installers add`.
	Resolve func(c *http.Client, s Source, edition string) (Release, error)
}

// Release is one ISO to download and how it is verified.
type Release struct {
	Name     string // catalog name
	Title    string // "Ubuntu 26.04.1 desktop"
	ISO      string // file name
	URL      string
	SHA256   string   // lower-case hex
	Verified []string // how the checksum is known to be the project's, for the record
	// SigURL is a detached signature over the ISO itself, checked after the download,
	// with SigKey (a file in keys/).
	SigURL, SigKey string
	// Keep are the files the checksum came from, kept next to the ISO so it can be
	// checked again without the internet.
	Keep map[string][]byte
}

var catalog = []Installer{
	{
		Name: "windows", Title: "Windows 11", Windows: true, SecureBoot: true,
		Home: "https://www.microsoft.com/software-download/windows11",
	},
	{
		Name: "ubuntu", Title: "Ubuntu LTS", SecureBoot: true,
		Home:     "https://ubuntu.com/download",
		Editions: []string{"desktop", "server"},
		Resolve:  resolveUbuntu,
	},
	{
		Name: "debian", Title: "Debian", SecureBoot: true,
		Home:     "https://www.debian.org/distrib/",
		Editions: []string{"netinst", "dvd"},
		Resolve:  resolveDebian,
	},
	{
		Name: "omarchy", Title: "Omarchy", SecureBoot: false,
		Home:    "https://omarchy.org",
		Resolve: resolveOmarchy,
	},
}

func findInstaller(name string) (Installer, bool) {
	for _, i := range catalog {
		if i.Name == name {
			return i, true
		}
	}
	return Installer{}, false
}

// validName is a name for an installer outside the catalog (route 4): short, plain.
var validName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)

// ---- finding a release

func httpGet(c *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "pocketagent-setup/"+version)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: larger than expected", url)
	}
	return b, nil
}

var ubuntuSeries = regexp.MustCompile(`href="([0-9]{2})\.04/"`)

// resolveUbuntu: the newest LTS series (YY.04, YY even) on releases.ubuntu.com, its
// SHA256SUMS signed by the Ubuntu CD image key, and the newest point release in it.
func resolveUbuntu(c *http.Client, s Source, edition string) (Release, error) {
	kind := map[string]string{"desktop": "desktop", "server": "live-server"}[edition]
	if kind == "" {
		return Release{}, fmt.Errorf("Ubuntu edition: desktop or server, not %q", edition)
	}
	index, err := httpGet(c, s.Ubuntu+"/", 1<<20)
	if err != nil {
		return Release{}, err
	}
	best := -1
	for _, m := range ubuntuSeries.FindAllSubmatch(index, -1) {
		if y, _ := strconv.Atoi(string(m[1])); y%2 == 0 && y > best {
			best = y
		}
	}
	if best < 0 {
		return Release{}, errors.New("no LTS release found on " + s.Ubuntu)
	}
	dir := fmt.Sprintf("%s/%02d.04", s.Ubuntu, best)
	pattern := regexp.MustCompile(fmt.Sprintf(`^ubuntu-(%02d\.04(?:\.[0-9]+)*)-%s-amd64\.iso$`, best, kind))
	r, err := fromSignedSums(c, dir+"/SHA256SUMS", dir+"/SHA256SUMS.gpg", "ubuntu-cdimage.asc", pattern)
	if err != nil {
		return Release{}, err
	}
	r.Name, r.URL = "ubuntu", dir+"/"+r.ISO
	r.Title = fmt.Sprintf("Ubuntu %s %s", versionIn(pattern, r.ISO), edition)
	return r, nil
}

// resolveDebian: the current stable release on cdimage.debian.org, its SHA256SUMS signed
// by a Debian CD signing key.
func resolveDebian(c *http.Client, s Source, edition string) (Release, error) {
	var dir string
	var pattern *regexp.Regexp
	switch edition {
	case "netinst":
		dir, pattern = s.Debian+"/current/amd64/iso-cd", regexp.MustCompile(`^debian-([0-9]+\.[0-9]+\.[0-9]+)-amd64-netinst\.iso$`)
	case "dvd":
		dir, pattern = s.Debian+"/current/amd64/iso-dvd", regexp.MustCompile(`^debian-([0-9]+\.[0-9]+\.[0-9]+)-amd64-DVD-1\.iso$`)
	default:
		return Release{}, fmt.Errorf("Debian edition: netinst or dvd, not %q", edition)
	}
	r, err := fromSignedSums(c, dir+"/SHA256SUMS", dir+"/SHA256SUMS.sign", "debian-cd.asc", pattern)
	if err != nil {
		return Release{}, err
	}
	r.Name, r.URL = "debian", dir+"/"+r.ISO
	r.Title = fmt.Sprintf("Debian %s %s", versionIn(pattern, r.ISO), edition)
	return r, nil
}

// resolveOmarchy: the latest release on GitHub, the checksum next to the ISO, and the
// ISO's own signature by the Omarchy key, checked after the download.
func resolveOmarchy(c *http.Client, s Source, _ string) (Release, error) {
	b, err := httpGet(c, s.OmarchyAPI, 1<<20)
	if err != nil {
		return Release{}, err
	}
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(b, &rel); err != nil {
		return Release{}, fmt.Errorf("the latest Omarchy release: %w", err)
	}
	v := strings.TrimPrefix(rel.Tag, "v")
	if !regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`).MatchString(v) {
		return Release{}, fmt.Errorf("unexpected Omarchy version %q", rel.Tag)
	}
	iso := "omarchy-" + v + ".iso"
	url := s.OmarchyISO + "/" + iso
	sums, err := httpGet(c, url+".sha256", 4096)
	if err != nil {
		return Release{}, err
	}
	sum, err := sumFor(sums, iso, true)
	if err != nil {
		return Release{}, err
	}
	return Release{
		Name: "omarchy", Title: "Omarchy " + v, ISO: iso, URL: url, SHA256: sum,
		SigURL: url + ".sig", SigKey: "omarchy.asc",
		Verified: []string{"SHA-256 from " + url + ".sha256", "signature on the ISO by the Omarchy key (checked after the download)"},
		Keep:     map[string][]byte{iso + ".sha256": sums},
	}, nil
}

// fromSignedSums fetches a checksum file and its signature, checks the signature with the
// key file, and picks the newest ISO matching pattern (its first group is the version).
func fromSignedSums(c *http.Client, sumsURL, sigURL, key string, pattern *regexp.Regexp) (Release, error) {
	sums, err := httpGet(c, sumsURL, 1<<20)
	if err != nil {
		return Release{}, err
	}
	sig, err := httpGet(c, sigURL, 64<<10)
	if err != nil {
		return Release{}, err
	}
	signer, err := checkSignature(key, bytes.NewReader(sums), sig)
	if err != nil {
		return Release{}, fmt.Errorf("%s: %w", sumsURL, err)
	}
	var names []string
	for name := range parseSums(sums) {
		if pattern.MatchString(name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return Release{}, fmt.Errorf("%s lists no ISO like %s", sumsURL, pattern)
	}
	sort.Slice(names, func(i, j int) bool {
		return versionLess(versionIn(pattern, names[i]), versionIn(pattern, names[j]))
	})
	iso := names[len(names)-1]
	base := sumsURL[strings.LastIndex(sumsURL, "/")+1:]
	sigBase := sigURL[strings.LastIndex(sigURL, "/")+1:]
	return Release{
		ISO: iso, SHA256: parseSums(sums)[iso],
		Verified: []string{fmt.Sprintf("SHA-256 from %s, signed by %s", sumsURL, signer)},
		Keep:     map[string][]byte{iso + "." + base: sums, iso + "." + sigBase: sig},
	}, nil
}

func versionIn(p *regexp.Regexp, name string) string {
	if m := p.FindStringSubmatch(name); len(m) > 1 {
		return m[1]
	}
	return ""
}

// versionLess compares dotted version numbers: 26.04 < 26.04.1 < 26.04.10.
func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// ---- checksums and signatures

var hexSum = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// parseSums reads a checksum file as sha256sum writes it: "HASH  NAME" or "HASH *NAME".
func parseSums(b []byte) map[string]string {
	m := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && hexSum.MatchString(f[0]) {
			m[strings.TrimPrefix(f[1], "*")] = strings.ToLower(f[0])
		}
	}
	return m
}

// sumFor finds the checksum of name in a checksum file. With bare, a file holding only a
// hash is accepted too.
func sumFor(b []byte, name string, bare bool) (string, error) {
	if s, ok := parseSums(b)[name]; ok {
		return s, nil
	}
	if t := strings.TrimSpace(string(b)); bare && hexSum.MatchString(t) {
		return strings.ToLower(t), nil
	}
	return "", fmt.Errorf("no SHA-256 for %s in the checksum file", name)
}

// NormalizeSum accepts a SHA-256 as people paste it: any case, spaces between groups.
func NormalizeSum(s string) (string, error) {
	s = strings.ToLower(strings.Join(strings.Fields(s), ""))
	if !hexSum.MatchString(s) {
		return "", errors.New("that is not a SHA-256 (64 hexadecimal characters)")
	}
	return s, nil
}

func sha256Of(r io.Reader) (string, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// checkSignature checks a detached signature (binary or armored) over signed with the
// keys in keys/name, and returns who signed: the key's user id and fingerprint.
func checkSignature(name string, signed io.Reader, sig []byte) (string, error) {
	kb, err := signingKeys.ReadFile("keys/" + name)
	if err != nil {
		return "", err
	}
	ring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(kb))
	if err != nil {
		return "", fmt.Errorf("the key file %s: %w", name, err)
	}
	cfg := &packet.Config{Time: time.Now}
	var signer *openpgp.Entity
	if bytes.HasPrefix(bytes.TrimSpace(sig), []byte("-----BEGIN")) {
		signer, err = openpgp.CheckArmoredDetachedSignature(ring, signed, bytes.NewReader(sig), cfg)
	} else {
		signer, err = openpgp.CheckDetachedSignature(ring, signed, bytes.NewReader(sig), cfg)
	}
	if err != nil {
		return "", fmt.Errorf("the signature does not check out: %w", err)
	}
	return describeKey(signer), nil
}

func describeKey(e *openpgp.Entity) string {
	id := ""
	for n := range e.Identities {
		if id == "" || n < id {
			id = n
		}
	}
	return fmt.Sprintf("%s (%X)", id, e.PrimaryKey.Fingerprint)
}

// ---- the boot loader in a slot

// Certificate authorities whose names show up in the signature of a UEFI boot loader, and
// what each means for Secure Boot on an ordinary PC.
var efiCAs = []struct{ Name, Note string }{
	{"Windows UEFI CA 2023", "Microsoft's new Windows CA: the machine's firmware needs it in its db"},
	{"Microsoft Windows Production PCA 2011", "Microsoft's Windows CA of 2011: in the db of almost every PC"},
	{"Microsoft UEFI CA 2023", "Microsoft's new CA for other boot loaders (shim)"},
	{"Microsoft Corporation UEFI CA 2011", "Microsoft's CA for other boot loaders (shim): in most PCs' db"},
}

// efiSigners reads a UEFI boot loader (a PE file) and returns the Microsoft CAs named in
// its signature. None: the loader is unsigned, or signed by someone the firmware does not
// know, so it only starts with Secure Boot off.
func efiSigners(pe []byte) ([]string, error) {
	if len(pe) < 0x40 || pe[0] != 'M' || pe[1] != 'Z' {
		return nil, errors.New("not a PE file")
	}
	off := int(binary.LittleEndian.Uint32(pe[0x3c:]))
	if off+24 > len(pe) || !bytes.Equal(pe[off:off+4], []byte("PE\x00\x00")) {
		return nil, errors.New("not a PE file")
	}
	opt := off + 24
	if opt+2 > len(pe) {
		return nil, errors.New("truncated PE file")
	}
	var dirs int
	switch binary.LittleEndian.Uint16(pe[opt:]) {
	case 0x10b: // PE32
		dirs = opt + 96
	case 0x20b: // PE32+
		dirs = opt + 112
	default:
		return nil, errors.New("unknown PE optional header")
	}
	cert := dirs + 4*8 // data directory 4: the certificate table, as a file offset
	if cert+8 > len(pe) {
		return nil, nil
	}
	at := int(binary.LittleEndian.Uint32(pe[cert:]))
	size := int(binary.LittleEndian.Uint32(pe[cert+4:]))
	if size == 0 {
		return nil, nil
	}
	if at <= 0 || size < 0 || at+size > len(pe) {
		return nil, errors.New("the certificate table lies outside the file")
	}
	blob := pe[at : at+size]
	var found []string
	for _, ca := range efiCAs {
		if bytes.Contains(blob, []byte(ca.Name)) {
			found = append(found, ca.Name)
		}
	}
	return found, nil
}

// ---- what a slot holds

// ManifestFile sits at the root of a filled slot; the stick's menu reads it.
const ManifestFile = "PA-INSTALLER.txt"

// GrubFile is read by pocketagent's boot menu (grub) to name the slot's entry.
const GrubFile = "pa-installer.cfg"

// Manifest describes what is in a slot.
type Manifest struct {
	Name       string
	Title      string
	ISO        string
	SHA256     string
	Verified   string
	SecureBoot bool   // the slot's boot loader is signed by a CA in an ordinary PC's db
	BootLoader string // the CAs in its signature, or "unsigned"
	Written    string // date
}

func (m Manifest) String() string {
	var b strings.Builder
	b.WriteString("# An installer put on this drive by pocketagent-setup (docs/decisions/0007-installers.md).\n")
	b.WriteString("# Start it from pocketagent's boot menu, or from the firmware's boot menu.\n")
	kv := [][2]string{
		{"name", m.Name}, {"title", m.Title}, {"iso", m.ISO}, {"sha256", m.SHA256},
		{"verified", m.Verified}, {"secure_boot", yesNo(m.SecureBoot)},
		{"boot_loader", m.BootLoader}, {"written", m.Written},
	}
	for _, x := range kv {
		fmt.Fprintf(&b, "%s=%s\n", x[0], oneLine(x[1]))
	}
	return b.String()
}

// Grub is the file pocketagent's grub sources from the slot: the entry's title and
// whether it needs Secure Boot off. Only plain characters reach grub.
func (m Manifest) Grub() string {
	return fmt.Sprintf("set pa_title=\"%s\"\nset pa_secure_boot=%s\n", grubSafe(m.Title), yesNo(m.SecureBoot))
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func grubSafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune(" .,()+-_:", r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ParseManifest reads a slot's manifest; unknown keys are ignored.
func ParseManifest(b []byte) (Manifest, error) {
	var m Manifest
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "name":
			m.Name = v
		case "title":
			m.Title = v
		case "iso":
			m.ISO = v
		case "sha256":
			m.SHA256 = v
		case "verified":
			m.Verified = v
		case "secure_boot":
			m.SecureBoot = v == "yes"
		case "boot_loader":
			m.BootLoader = v
		case "written":
			m.Written = v
		}
	}
	if m.Name == "" {
		return m, errors.New("no name in the installer manifest")
	}
	return m, nil
}

// Slot is an installer slot as found on the stick.
type Slot struct {
	Label    string
	Dir      string    // where it is mounted
	Manifest *Manifest // nil: empty, or holding something pocketagent did not put there
	Files    int       // entries at its root, apart from the file system's own
}

// chooseSlot picks the slot for an installer: PA-WINDOWS for Windows; for the others the
// slot that already holds the same installer, else the first empty one. want forces one.
func chooseSlot(slots []Slot, name string, windows bool, want string) (Slot, error) {
	if want != "" {
		for _, s := range slots {
			if strings.EqualFold(s.Label, want) {
				if windows != (s.Label == "PA-WINDOWS") {
					return Slot{}, fmt.Errorf("%s is not a slot for %s", s.Label, name)
				}
				return s, nil
			}
		}
		return Slot{}, fmt.Errorf("the stick has no slot %s", want)
	}
	var linux []Slot
	for _, s := range slots {
		if s.Label == "PA-WINDOWS" {
			if windows {
				return s, nil
			}
			continue
		}
		linux = append(linux, s)
	}
	if windows {
		return Slot{}, errors.New("the stick has no PA-WINDOWS slot: run pocketagent-setup layout first")
	}
	for _, s := range linux {
		if s.Manifest != nil && s.Manifest.Name == name {
			return s, nil
		}
	}
	for _, s := range linux {
		if s.Manifest == nil && s.Files == 0 {
			return s, nil
		}
	}
	if len(linux) == 0 {
		return Slot{}, errors.New("the stick has no Linux slots: run pocketagent-setup layout first")
	}
	return Slot{}, errors.New("every Linux slot is taken; pass --slot PA-LINUXn to replace one")
}

// ---- copying an ISO's files into a FAT32 slot

// fat32Max is the largest file FAT32 holds.
const fat32Max = 1<<32 - 1

// wimPart is the size of each part of a split install.wim, in MiB: under 4 GiB with room.
const wimPart = 3800

// isWindowsImage: the one file of a Windows ISO that may be over 4 GiB, split on copy.
func isWindowsImage(rel string) bool { return strings.EqualFold(rel, "sources/install.wim") }

// checkFiles looks at an ISO's files (slash-separated paths and sizes) before anything is
// erased: they must fit FAT32, apart from install.wim on a Windows ISO, and the slot.
func checkFiles(files map[string]int64, windows bool, room int64) (split bool, err error) {
	var total int64
	for rel, size := range files {
		total += size
		if size <= fat32Max {
			continue
		}
		if windows && isWindowsImage(rel) {
			split = true
			continue
		}
		return false, fmt.Errorf("%s is %s, too big for a FAT32 slot", rel, human(size))
	}
	if windows {
		ok := false
		for rel := range files {
			if isWindowsImage(rel) || strings.EqualFold(rel, "sources/install.esd") {
				ok = true
			}
		}
		if !ok {
			return false, errors.New("this is not a Windows installation ISO (no sources/install.wim)")
		}
	}
	if !windows {
		if _, ok := lookupFold(files, "EFI/BOOT/BOOTX64.EFI"); !ok {
			return false, errors.New("this ISO has no EFI/BOOT/BOOTX64.EFI: it cannot start from a slot with UEFI")
		}
	}
	if total > room {
		return false, tooBigError{Need: total, Room: room}
	}
	return split, nil
}

// tooBigError: an ISO's files do not fit the slot.
type tooBigError struct{ Need, Room int64 }

func (e tooBigError) Error() string {
	return fmt.Sprintf("its files need %s, the slot has %s", human(e.Need), human(e.Room))
}

func lookupFold(files map[string]int64, rel string) (string, bool) {
	for k := range files {
		if strings.EqualFold(k, rel) {
			return k, true
		}
	}
	return "", false
}
