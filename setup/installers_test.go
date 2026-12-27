package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// The real SHA256SUMS of Ubuntu 26.04 and its signature, from releases.ubuntu.com
// (2026-12-18): checked with the embedded Ubuntu key.
func TestUbuntuSignatureReal(t *testing.T) {
	sums, err := os.ReadFile("testdata/ubuntu-SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile("testdata/ubuntu-SHA256SUMS.gpg")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := checkSignature("ubuntu-cdimage.asc", bytes.NewReader(sums), sig)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(signer, "843938DF228D22F7B3742BC0D94AA3F0EFE21092") {
		t.Errorf("signer %q", signer)
	}
	bad := bytes.Replace(sums, []byte("601e30fb"), []byte("601e30fc"), 1)
	if _, err := checkSignature("ubuntu-cdimage.asc", bytes.NewReader(bad), sig); err == nil {
		t.Error("a changed SHA256SUMS passed the signature check")
	}
	if _, err := checkSignature("omarchy.asc", bytes.NewReader(sums), sig); err == nil {
		t.Error("Ubuntu's signature passed with Omarchy's key")
	}
}

// Every embedded key file holds exactly the keys decision 0007 names.
func TestEmbeddedKeys(t *testing.T) {
	want := map[string][]string{
		"ubuntu-cdimage.asc": {"843938DF228D22F7B3742BC0D94AA3F0EFE21092"},
		"debian-cd.asc":      {"10460DAD76165AD81FBC0CE9988021A964E6EA7D", "DF9B9C49EAA9298432589D76DA87E80D6294BE9B", "F41D30342F3546695F65C66942468F4009EA8AC3"},
		"omarchy.asc":        {"40DFB630FF42BCFFB047046CF0134EE680CAC571"},
	}
	for name, fprs := range want {
		b, err := keyFiles.ReadFile("keys/" + name)
		if err != nil {
			t.Fatal(err)
		}
		ring, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var got []string
		for _, e := range ring {
			got = append(got, fmt.Sprintf("%X", e.PrimaryKey.Fingerprint))
		}
		if strings.Join(got, " ") != strings.Join(fprs, " ") {
			t.Errorf("%s: keys %v, want %v", name, got, fprs)
		}
	}
}

// testKeys replaces the embedded keys with one made for the test, under every file name.
func testKeys(t *testing.T) *openpgp.Entity {
	t.Helper()
	e, err := openpgp.NewEntity("pocketagent test", "", "test@example.invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w, _ := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	if err := e.Serialize(w); err != nil {
		t.Fatal(err)
	}
	w.Close()
	old := signingKeys
	m := fstest.MapFS{}
	for _, n := range []string{"ubuntu-cdimage.asc", "debian-cd.asc", "omarchy.asc"} {
		m["keys/"+n] = &fstest.MapFile{Data: buf.Bytes()}
	}
	signingKeys = m
	t.Cleanup(func() { signingKeys = old })
	return e
}

func sign(t *testing.T, e *openpgp.Entity, data []byte, armored bool) []byte {
	t.Helper()
	var sig bytes.Buffer
	var err error
	if armored {
		err = openpgp.ArmoredDetachSign(&sig, e, bytes.NewReader(data), nil)
	} else {
		err = openpgp.DetachSign(&sig, e, bytes.NewReader(data), nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return sig.Bytes()
}

func hexSHA(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

var fixedTime = time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)

// A fake of the four official sources.
func fakeSources(t *testing.T, e *openpgp.Entity) (Source, map[string][]byte) {
	t.Helper()
	isos := map[string][]byte{
		"ubuntu-26.04-desktop-amd64.iso":       []byte("old point release"),
		"ubuntu-26.04.1-desktop-amd64.iso":     []byte("ubuntu desktop"),
		"ubuntu-26.04.1-live-server-amd64.iso": []byte("ubuntu server"),
		"debian-13.4.0-amd64-netinst.iso":      []byte("debian netinst"),
		"omarchy-4.6.1.iso":                    []byte("omarchy"),
	}
	var ub, deb bytes.Buffer
	for n, b := range isos {
		switch {
		case strings.HasPrefix(n, "ubuntu"):
			fmt.Fprintf(&ub, "%s *%s\n", hexSHA(b), n)
		case strings.HasPrefix(n, "debian"):
			fmt.Fprintf(&deb, "%s  %s\n", hexSHA(b), n)
		}
	}
	fmt.Fprintf(&ub, "%s *ubuntu-26.04.1-wsl-amd64.wsl\n", strings.Repeat("a", 64))
	files := map[string][]byte{
		"/ubuntu/":                                       []byte(`<a href="24.04/">24.04</a> <a href="25.10/">25.10</a> <a href="26.04/">26.04</a> <a href="26.10/">26.10</a> <a href="27.04/">27.04</a>`),
		"/ubuntu/26.04/SHA256SUMS":                       ub.Bytes(),
		"/ubuntu/26.04/SHA256SUMS.gpg":                   sign(t, e, ub.Bytes(), true),
		"/debian/current/amd64/iso-cd/SHA256SUMS":        deb.Bytes(),
		"/debian/current/amd64/iso-cd/SHA256SUMS.sign":   sign(t, e, deb.Bytes(), false),
		"/omarchy/api":                                   []byte(`{"tag_name":"v4.6.1"}`),
		"/omarchy/iso/omarchy-4.6.1.iso.sha256":          []byte(hexSHA(isos["omarchy-4.6.1.iso"]) + "  omarchy-4.6.1.iso\n"),
		"/omarchy/iso/omarchy-4.6.1.iso.sig":             sign(t, e, isos["omarchy-4.6.1.iso"], true),
		"/omarchy/iso/omarchy-4.6.1.iso":                 isos["omarchy-4.6.1.iso"],
		"/ubuntu/26.04/ubuntu-26.04.1-desktop-amd64.iso": isos["ubuntu-26.04.1-desktop-amd64.iso"],
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "", fixedTime, bytes.NewReader(b))
	}))
	t.Cleanup(srv.Close)
	return Source{Ubuntu: srv.URL + "/ubuntu", Debian: srv.URL + "/debian", OmarchyAPI: srv.URL + "/omarchy/api", OmarchyISO: srv.URL + "/omarchy/iso"}, isos
}

func TestResolve(t *testing.T) {
	e := testKeys(t)
	src, isos := fakeSources(t, e)
	c := http.DefaultClient
	for _, x := range []struct {
		name, edition, iso, title string
	}{
		// 27.04 is not LTS (odd year); 26.04.1 is newer than 26.04.
		{"ubuntu", "desktop", "ubuntu-26.04.1-desktop-amd64.iso", "Ubuntu 26.04.1 desktop"},
		{"ubuntu", "server", "ubuntu-26.04.1-live-server-amd64.iso", "Ubuntu 26.04.1 server"},
		{"debian", "netinst", "debian-13.4.0-amd64-netinst.iso", "Debian 13.4.0 netinst"},
		{"omarchy", "", "omarchy-4.6.1.iso", "Omarchy 4.6.1"},
	} {
		inst, _ := findInstaller(x.name)
		r, err := inst.Resolve(c, src, x.edition)
		if err != nil {
			t.Fatalf("%s %s: %v", x.name, x.edition, err)
		}
		if r.ISO != x.iso || r.Title != x.title || r.SHA256 != hexSHA(isos[x.iso]) {
			t.Errorf("%s %s: got %s %q %s", x.name, x.edition, r.ISO, r.Title, r.SHA256)
		}
		if !strings.HasSuffix(r.URL, "/"+x.iso) || len(r.Verified) == 0 || len(r.Keep) == 0 {
			t.Errorf("%s: incomplete release %+v", x.name, r)
		}
	}
	inst, _ := findInstaller("ubuntu")
	if _, err := inst.Resolve(c, src, "kde"); err == nil {
		t.Error("an unknown edition was accepted")
	}
}

// A checksum file signed by someone else is refused.
func TestResolveWrongSigner(t *testing.T) {
	e := testKeys(t)
	src, _ := fakeSources(t, e)
	other, _ := openpgp.NewEntity("someone else", "", "x@example.invalid", nil)
	var buf bytes.Buffer
	w, _ := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	_ = other.Serialize(w)
	w.Close()
	signingKeys = fstest.MapFS{"keys/debian-cd.asc": &fstest.MapFile{Data: buf.Bytes()}}
	inst, _ := findInstaller("debian")
	if _, err := inst.Resolve(http.DefaultClient, src, "netinst"); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("a wrongly signed SHA256SUMS: %v", err)
	}
}

func TestDownloadResumeAndMismatch(t *testing.T) {
	e := testKeys(t)
	src, isos := fakeSources(t, e)
	dir := t.TempDir()
	name := "ubuntu-26.04.1-desktop-amd64.iso"
	url := src.Ubuntu + "/26.04/" + name
	dest := filepath.Join(dir, name)
	want := hexSHA(isos[name])
	// Half a download left from before.
	if err := os.WriteFile(dest+".part", isos[name][:5], 0o644); err != nil {
		t.Fatal(err)
	}
	if err := download(http.DefaultClient, url, dest, want, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); !bytes.Equal(b, isos[name]) {
		t.Errorf("resumed download is %q", b)
	}
	// A whole .part already there (the server answers 416).
	os.Rename(dest, dest+".part")
	if err := download(http.DefaultClient, url, dest, want, nil); err != nil {
		t.Fatalf("whole partial file: %v", err)
	}
	// A wrong checksum: nothing ends up in place, the part is gone.
	dest2 := filepath.Join(dir, "x.iso")
	if err := download(http.DefaultClient, url, dest2, strings.Repeat("0", 64), nil); err == nil {
		t.Fatal("a download with the wrong checksum was accepted")
	}
	for _, p := range []string{dest2, dest2 + ".part"} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was left behind", p)
		}
	}
}

func TestSums(t *testing.T) {
	b := []byte("# comment\n" + strings.Repeat("A", 64) + " *one.iso\n" + strings.Repeat("b", 64) + "  two.iso\nbad line\n")
	m := parseSums(b)
	if m["one.iso"] != strings.Repeat("a", 64) || m["two.iso"] != strings.Repeat("b", 64) || len(m) != 2 {
		t.Errorf("parseSums: %v", m)
	}
	if _, err := sumFor(b, "three.iso", true); err == nil {
		t.Error("sumFor found a missing file")
	}
	if s, err := sumFor([]byte(strings.Repeat("C", 64)+"\n"), "x.iso", true); err != nil || s != strings.Repeat("c", 64) {
		t.Errorf("bare hash: %q %v", s, err)
	}
	if s, err := NormalizeSum(" ABCD " + strings.Repeat("0", 60)); err != nil || s != "abcd"+strings.Repeat("0", 60) {
		t.Errorf("NormalizeSum: %q %v", s, err)
	}
	if _, err := NormalizeSum("abc"); err == nil {
		t.Error("NormalizeSum accepted a short hash")
	}
}

func TestVersionLess(t *testing.T) {
	for _, c := range [][2]string{{"26.04", "26.04.1"}, {"26.04.2", "26.04.10"}, {"13.4.0", "13.10.0"}} {
		if !versionLess(c[0], c[1]) || versionLess(c[1], c[0]) {
			t.Errorf("%s < %s", c[0], c[1])
		}
	}
}

// fakePE builds a PE32+ file with a certificate table holding blob.
func fakePE(blob []byte) []byte {
	pe := make([]byte, 0x200)
	pe[0], pe[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(pe[0x3c:], 0x80)
	copy(pe[0x80:], "PE\x00\x00")
	opt := 0x80 + 24
	binary.LittleEndian.PutUint16(pe[opt:], 0x20b)
	cert := opt + 112 + 4*8
	if blob != nil {
		binary.LittleEndian.PutUint32(pe[cert:], uint32(len(pe)))
		binary.LittleEndian.PutUint32(pe[cert+4:], uint32(len(blob)))
		pe = append(pe, blob...)
	}
	return pe
}

func TestEFISigners(t *testing.T) {
	got, err := efiSigners(fakePE([]byte("....Microsoft Corporation UEFI CA 2011....")))
	if err != nil || len(got) != 1 || got[0] != "Microsoft Corporation UEFI CA 2011" {
		t.Errorf("shim: %v %v", got, err)
	}
	got, _ = efiSigners(fakePE([]byte("Windows UEFI CA 2023")))
	if len(got) != 1 || got[0] != "Windows UEFI CA 2023" {
		t.Errorf("Windows 2023: %v", got)
	}
	if got, err := efiSigners(fakePE(nil)); err != nil || len(got) != 0 {
		t.Errorf("unsigned: %v %v", got, err)
	}
	if _, err := efiSigners([]byte("not a PE file at all, just some text that is long enough....")); err == nil {
		t.Error("text passed as a PE file")
	}
	bad := fakePE([]byte("x"))
	binary.LittleEndian.PutUint32(bad[0x80+24+112+32+4:], 1<<20)
	if _, err := efiSigners(bad); err == nil {
		t.Error("a certificate table beyond the file was accepted")
	}
}

func TestManifest(t *testing.T) {
	m := Manifest{Name: "ubuntu", Title: "Ubuntu 26.04.1 \"desktop\"; reboot", ISO: "u.iso", SHA256: "ab",
		Verified: "signed\nby someone", SecureBoot: true, BootLoader: "signed through X", Written: "2026-12-18"}
	back, err := ParseManifest([]byte(m.String()))
	if err != nil {
		t.Fatal(err)
	}
	if back.Name != "ubuntu" || !back.SecureBoot || back.Verified != "signed by someone" || back.ISO != "u.iso" {
		t.Errorf("round trip: %+v", back)
	}
	g := m.Grub()
	if strings.Count(g, `"`) != 2 || strings.Contains(g, ";") || !strings.Contains(g, "pa_secure_boot=yes") {
		t.Errorf("grub file lets odd characters through: %q", g)
	}
	if _, err := ParseManifest([]byte("# nothing\n")); err == nil {
		t.Error("a manifest without a name was accepted")
	}
}

func TestChooseSlot(t *testing.T) {
	ub := &Manifest{Name: "ubuntu"}
	slots := []Slot{
		{Label: "PA-WINDOWS"},
		{Label: "PA-LINUX1", Manifest: &Manifest{Name: "debian"}, Files: 3},
		{Label: "PA-LINUX2", Manifest: ub, Files: 3},
		{Label: "PA-LINUX3"},
	}
	for _, c := range []struct {
		name    string
		windows bool
		want    string
		label   string
	}{
		{"windows", true, "", "PA-WINDOWS"},
		{"ubuntu", false, "", "PA-LINUX2"},  // where it already is
		{"omarchy", false, "", "PA-LINUX3"}, // the first empty one
		{"omarchy", false, "pa-linux1", "PA-LINUX1"},
	} {
		s, err := chooseSlot(slots, c.name, c.windows, c.want)
		if err != nil || s.Label != c.label {
			t.Errorf("%s: %s %v, want %s", c.name, s.Label, err, c.label)
		}
	}
	if _, err := chooseSlot(slots, "ubuntu", false, "PA-WINDOWS"); err == nil {
		t.Error("Linux was allowed into PA-WINDOWS")
	}
	if _, err := chooseSlot(slots, "windows", true, "PA-LINUX3"); err == nil {
		t.Error("Windows was allowed into a Linux slot")
	}
	full := slots[:3]
	if _, err := chooseSlot(full, "omarchy", false, ""); err == nil {
		t.Error("a full stick still gave a slot")
	}
	if _, err := chooseSlot(nil, "windows", true, ""); err == nil {
		t.Error("a stick without slots gave one")
	}
	// A slot with files of someone else's is not "empty".
	if _, err := chooseSlot([]Slot{{Label: "PA-LINUX1", Files: 2}}, "debian", false, ""); err == nil {
		t.Error("a slot holding foreign files was taken as empty")
	}
}

func TestCheckFiles(t *testing.T) {
	linux := map[string]int64{"EFI/boot/bootx64.efi": 1 << 20, "casper/filesystem.squashfs": 3 << 30}
	if split, err := checkFiles(linux, false, linuxSlotRoom); err != nil || split {
		t.Errorf("Ubuntu-like ISO: %v %v", split, err)
	}
	if _, err := checkFiles(map[string]int64{"EFI/BOOT/BOOTX64.EFI": 1, "big.squashfs": 5 << 30}, false, linuxSlotRoom); err == nil {
		t.Error("a file over 4 GiB on a Linux ISO was accepted")
	}
	if _, err := checkFiles(map[string]int64{"boot/grub/grub.cfg": 1}, false, linuxSlotRoom); err == nil {
		t.Error("an ISO without a UEFI boot loader was accepted")
	}
	win := map[string]int64{"efi/boot/bootx64.efi": 1 << 20, "sources/install.wim": 6 << 30, "setup.exe": 1 << 20}
	if split, err := checkFiles(win, true, linuxSlotRoom); err != nil || !split {
		t.Errorf("Windows ISO: split %v, %v", split, err)
	}
	if _, err := checkFiles(map[string]int64{"efi/boot/bootx64.efi": 1}, true, linuxSlotRoom); err == nil {
		t.Error("an ISO without install.wim passed as Windows")
	}
	if _, err := checkFiles(map[string]int64{"EFI/BOOT/BOOTX64.EFI": 1, "a": 4 << 30, "b": 4 << 30}, false, linuxSlotRoom); err == nil {
		t.Error("an ISO bigger than the slot was accepted")
	}
}

// writeSlot end to end, with a folder standing in for the mounted ISO.
func TestWriteSlot(t *testing.T) {
	iso := t.TempDir()
	os.MkdirAll(filepath.Join(iso, "EFI", "BOOT"), 0o755)
	os.WriteFile(filepath.Join(iso, "EFI", "BOOT", "BOOTX64.EFI"), fakePE([]byte("Microsoft Corporation UEFI CA 2011")), 0o644)
	os.MkdirAll(filepath.Join(iso, "casper"), 0o755)
	os.WriteFile(filepath.Join(iso, "casper", "vmlinuz"), []byte("kernel"), 0o644)
	slot := t.TempDir()
	os.WriteFile(filepath.Join(slot, "old.txt"), []byte("from before"), 0o644)
	os.Mkdir(filepath.Join(slot, "System Volume Information"), 0o755)

	oldMount := mountISO
	mountISO = func(string) (string, func(), error) { return iso, func() {}, nil }
	t.Cleanup(func() { mountISO = oldMount })
	in := &installRun{out: &bytes.Buffer{}, slots: []Slot{readSlot("PA-LINUX1", slot)}}
	inst, _ := findInstaller("ubuntu")
	rel := Release{Name: "ubuntu", Title: "Ubuntu 26.04.1 desktop", ISO: "u.iso", SHA256: "ab", Verified: []string{"test"}}
	// The slot holds foreign files and there is no terminal to say yes: refused, untouched.
	if err := in.writeSlot(inst, rel, "u.iso"); err == nil {
		t.Fatal("a slot with foreign files was overwritten without a yes")
	}
	if _, err := os.Stat(filepath.Join(slot, "old.txt")); err != nil {
		t.Fatal("the refused write changed the slot")
	}
	os.Remove(filepath.Join(slot, "old.txt"))
	in.slots = []Slot{readSlot("PA-LINUX1", slot)}
	if err := in.writeSlot(inst, rel, "u.iso"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(slot, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	m, _ := ParseManifest(b)
	if !m.SecureBoot || m.Name != "ubuntu" || !strings.Contains(m.BootLoader, "UEFI CA 2011") {
		t.Errorf("manifest: %+v", m)
	}
	if _, err := os.Stat(filepath.Join(slot, "casper", "vmlinuz")); err != nil {
		t.Error("the ISO's files were not copied")
	}
	if _, err := os.Stat(filepath.Join(slot, "System Volume Information")); err != nil {
		t.Error("the file system's own folder was removed")
	}
	if in.slots[0].Manifest == nil {
		t.Error("the slot list was not updated")
	}
}

func TestClearDirKeepsOurAnswerFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Autounattend.xml", "<!-- "+unattendMarker+" -->")
	write("sources/install.swm", "old windows")
	write("setup.exe", "old")
	write("System Volume Information/x", "fs")
	if err := clearDir(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if got := strings.Join(left, ","); got != "Autounattend.xml,System Volume Information" {
		t.Fatalf("left after clearDir: %s", got)
	}

	// Someone else's answer file goes, like everything else in the slot.
	write("autounattend.xml", "<unattend/>")
	if err := os.Remove(filepath.Join(dir, "Autounattend.xml")); err != nil {
		t.Fatal(err)
	}
	if err := clearDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "autounattend.xml")); !os.IsNotExist(err) {
		t.Fatalf("a foreign answer file was kept: %v", err)
	}
}

// Windows 11 26H2 (an 8.9 GB ISO, files of 8.28 GiB) in a PA-WINDOWS of 8 GiB: refused
// before anything is checked, copied or written, with what to do; 16 GiB takes it.
func TestWindowsSlotTooSmall(t *testing.T) {
	oldSize := volumeSize
	volumeSize = func(string) (int64, error) { return 8 * gib, nil }
	t.Cleanup(func() { volumeSize = oldSize })
	iso := filepath.Join(t.TempDir(), "Win11_26H2_Dutch_x64.iso")
	f, err := os.Create(iso)
	if err != nil {
		t.Fatal(err)
	}
	f.Truncate(8900 * 1000 * 1000) // sparse
	f.Close()
	slot := t.TempDir()
	in := &installRun{out: &bytes.Buffer{}, isos: t.TempDir(), slots: []Slot{readSlot("PA-WINDOWS", slot)}}
	inst, _ := findInstaller("windows")
	for _, err := range []error{in.fitsSlot(inst, iso), in.addFile("windows", iso, strings.Repeat("0", 64))} {
		if err == nil || !strings.Contains(err.Error(), "does not fit") || !strings.Contains(err.Error(), "layout` again") ||
			!strings.Contains(err.Error(), "16.0 GiB") {
			t.Errorf("an ISO bigger than PA-WINDOWS: %v", err)
		}
	}
	if isos, _ := filepath.Glob(filepath.Join(in.isos, "*")); len(isos) != 0 {
		t.Errorf("copied to PA-DATA anyway: %v", isos)
	}

	// writeSlot's exact check on the ISO's files says the same, before the slot is touched.
	files := t.TempDir()
	os.MkdirAll(filepath.Join(files, "sources"), 0o755)
	wim, _ := os.Create(filepath.Join(files, "sources", "install.wim"))
	wim.Truncate(8280 * mib)
	wim.Close()
	oldMount := mountISO
	mountISO = func(string) (string, func(), error) { return files, func() {}, nil }
	t.Cleanup(func() { mountISO = oldMount })
	rel := Release{Name: "windows", Title: "Windows 11", ISO: filepath.Base(iso), SHA256: "ab"}
	if err := in.writeSlot(inst, rel, iso); err == nil || !strings.Contains(err.Error(), "layout` again") {
		t.Errorf("writeSlot into a small PA-WINDOWS: %v", err)
	}
	if entries, _ := os.ReadDir(slot); len(entries) != 0 {
		t.Error("the slot was written to")
	}

	volumeSize = func(string) (int64, error) { return 16 * gib, nil }
	if err := in.fitsSlot(inst, iso); err != nil {
		t.Errorf("16 GiB: %v", err)
	}
}
