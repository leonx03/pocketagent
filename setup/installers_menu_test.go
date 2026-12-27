package main

import (
	"bufio"
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// typing replaces what the person types for the rest of the test.
func typing(t *testing.T, lines ...string) {
	t.Helper()
	old := stdin
	stdin = bufio.NewReader(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	t.Cleanup(func() { stdin = old })
}

// fakeISO makes the files of a mounted ISO and serves them for every mountISO call.
func fakeISO(t *testing.T, windows bool) {
	t.Helper()
	iso := t.TempDir()
	os.MkdirAll(filepath.Join(iso, "EFI", "BOOT"), 0o755)
	ca := "Microsoft Corporation UEFI CA 2011"
	if windows {
		ca = "Microsoft Windows Production PCA 2011"
		os.MkdirAll(filepath.Join(iso, "sources"), 0o755)
		os.WriteFile(filepath.Join(iso, "sources", "install.wim"), []byte("wim"), 0o644)
	}
	os.WriteFile(filepath.Join(iso, "EFI", "BOOT", "BOOTX64.EFI"), fakePE([]byte(ca)), 0o644)
	old := mountISO
	mountISO = func(string) (string, func(), error) { return iso, func() {}, nil }
	t.Cleanup(func() { mountISO = old })
}

// menuRun is an installRun on empty slots, with no browser and the given Downloads folder.
func menuRun(t *testing.T, downloads string) (*installRun, *bytes.Buffer, *[]string) {
	t.Helper()
	var opened []string
	oldOpen, oldDirs := openURL, downloadDirs
	openURL = func(u string) error { opened = append(opened, u); return nil }
	downloadDirs = func() []string { return []string{downloads} }
	t.Cleanup(func() { openURL, downloadDirs = oldOpen, oldDirs })
	out := &bytes.Buffer{}
	var slots []Slot
	for _, l := range []string{"PA-WINDOWS", "PA-LINUX1"} {
		slots = append(slots, readSlot(l, t.TempDir()))
	}
	return &installRun{out: out, isos: t.TempDir(), slots: slots, client: http.DefaultClient}, out, &opened
}

func TestPick(t *testing.T) {
	typing(t, "9", "abc", "", "2")
	var out bytes.Buffer
	i, ok := pick(&out, []string{"one", "two"})
	if !ok || i != 1 {
		t.Fatalf("pick: %d %v\n%s", i, ok, out.String())
	}
	if !strings.Contains(out.String(), "  1. one\n  2. two\n") || strings.Count(out.String(), "not one of the numbers") != 3 {
		t.Errorf("pick output:\n%s", out.String())
	}
	// The input ends (no person): no choice, and no endless loop.
	stdin = bufio.NewReader(strings.NewReader("7"))
	if _, ok := pick(&out, []string{"one"}); ok {
		t.Error("pick chose something from input that ended")
	}
}

func TestFindWindowsISOs(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(a, "Win11_25H2_Dutch_x64.iso"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(b, "win11_25H2_English_x64v2.ISO"), []byte("new"), 0o644)
	os.WriteFile(filepath.Join(a, "ubuntu.iso"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(a, "Win11.iso.part"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(a, "Windows.iso"), 0o755)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(a, "Win11_25H2_Dutch_x64.iso"), old, old)
	got := findWindowsISOs(a, b, a, filepath.Join(a, "missing"))
	if len(got) != 2 || filepath.Base(got[0].Path) != "win11_25H2_English_x64v2.ISO" || got[1].Size != 3 {
		t.Errorf("found %+v", got)
	}
	for _, x := range [][2]string{
		{filepath.Join(a, "Win11_25H2_Dutch_x64.iso"), "Dutch"},
		{"Win11_24H2_EnglishInternational_x64v2.iso", "EnglishInternational"},
		{"Windows.iso", ""},
	} {
		if got := isoLanguage(x[0]); got != x[1] {
			t.Errorf("isoLanguage(%s) = %q, want %q", x[0], got, x[1])
		}
	}
}

// Windows from the menu: the ISO in Downloads is offered by number, Microsoft's page opens
// on request, a malformed hash is asked again, and the right one fills PA-WINDOWS.
func TestMenuWindows(t *testing.T) {
	downloads := t.TempDir()
	content := []byte("a windows iso")
	os.WriteFile(filepath.Join(downloads, "Win11_25H2_Dutch_x64.iso"), content, 0o644)
	os.WriteFile(filepath.Join(downloads, "other.iso"), []byte("x"), 0o644)
	fakeISO(t, true)
	in, out, opened := menuRun(t, downloads)
	typing(t, "1", "1", "2", "not a hash", strings.ToUpper(hexSHA(content)), "5")
	if err := in.menu(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	o := out.String()
	for _, want := range []string{"Win11_25H2_Dutch_x64.iso", "the line for Dutch", "Verify your download", "That is not a SHA-256", "Done: Windows 11"} {
		if !strings.Contains(o, want) {
			t.Errorf("output lacks %q:\n%s", want, o)
		}
	}
	if strings.Contains(o, "other.iso") {
		t.Error("an ISO that is not Windows was offered")
	}
	if len(*opened) != 1 || !strings.Contains((*opened)[0], "microsoft.com") {
		t.Errorf("opened %v", *opened)
	}
	m := in.slots[0].Manifest
	if m == nil || m.Name != "windows" || m.SHA256 != hexSHA(content) || !strings.Contains(m.Verified, "pasted by the person") {
		t.Fatalf("PA-WINDOWS: %+v", m)
	}
	if !strings.Contains(o, "[on the stick, in PA-WINDOWS]") {
		t.Error("the menu does not show Windows on the stick afterwards")
	}
}

// A SHA-256 that does not match: the ISO is not used, the menu says why and goes on.
func TestMenuWindowsWrongHash(t *testing.T) {
	downloads := t.TempDir()
	os.WriteFile(filepath.Join(downloads, "Win11_25H2_Dutch_x64.iso"), []byte("damaged"), 0o644)
	fakeISO(t, true)
	in, out, _ := menuRun(t, downloads)
	typing(t, "1", "1", "1", strings.Repeat("ab", 32), "5")
	if err := in.menu(); err != nil {
		t.Fatal(err)
	}
	if o := out.String(); !strings.Contains(o, "That did not work") || !strings.Contains(o, "same language") {
		t.Errorf("output:\n%s", o)
	}
	if in.slots[0].Manifest != nil || in.slots[0].Files != 0 {
		t.Error("a Windows ISO with the wrong SHA-256 was put in the slot")
	}
	if isos, _ := filepath.Glob(filepath.Join(in.isos, "*.iso")); len(isos) != 0 {
		t.Errorf("kept on PA-DATA: %v", isos)
	}
}

// No ISO yet: the steps and Microsoft's page, then the download is found on the next look.
func TestMenuWindowsDownloadSteps(t *testing.T) {
	downloads := t.TempDir()
	in, out, opened := menuRun(t, downloads)
	typing(t, "1", "1", "", "3", "5")
	if err := in.menu(); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	if !strings.Contains(o, "No Windows ISO (Win*.iso) found") || !strings.Contains(o, "multi-edition ISO for x64 devices") {
		t.Errorf("output:\n%s", o)
	}
	if len(*opened) != 1 {
		t.Errorf("opened %v", *opened)
	}
}

// Ubuntu from the menu: the edition is a numbered choice; download and checks as `get`.
func TestMenuLinuxEdition(t *testing.T) {
	e := testKeys(t)
	src, _ := fakeSources(t, e)
	fakeISO(t, false)
	in, out, _ := menuRun(t, t.TempDir())
	in.src = src
	typing(t, "2", "1", "5")
	if err := in.menu(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Desktop: with a graphical desktop") {
		t.Errorf("no edition choice:\n%s", out)
	}
	m := in.slots[1].Manifest
	if m == nil || m.Title != "Ubuntu 26.04.1 desktop" || !m.SecureBoot {
		t.Fatalf("PA-LINUX1: %+v\n%s", m, out)
	}
}

// Omarchy warns about Secure Boot first; going back downloads nothing.
func TestMenuOmarchyBack(t *testing.T) {
	in, out, _ := menuRun(t, t.TempDir())
	in.src = Source{OmarchyAPI: "http://127.0.0.1:0/never"}
	typing(t, "4", "2", "5")
	if err := in.menu(); err != nil {
		t.Fatal(err)
	}
	if o := out.String(); !strings.Contains(o, "only starts with Secure Boot off") || strings.Contains(o, "Looking up") {
		t.Errorf("output:\n%s", o)
	}
}

// Every Linux slot taken: the menu asks which to replace, and the replace still needs a
// yes at a terminal (none here), so the slot stays as it was.
func TestMenuLinuxSlotsTaken(t *testing.T) {
	e := testKeys(t)
	src, _ := fakeSources(t, e)
	fakeISO(t, false)
	in, out, _ := menuRun(t, t.TempDir())
	in.src = src
	dir := in.slots[1].Dir
	m := Manifest{Name: "debian", Title: "Debian 13.4.0 netinst", SecureBoot: true}
	os.WriteFile(filepath.Join(dir, ManifestFile), []byte(m.String()), 0o644)
	in.slots[1] = readSlot("PA-LINUX1", dir)
	typing(t, "2", "1", "1", "5")
	if err := in.menu(); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	if !strings.Contains(o, "Every Linux slot is taken") || !strings.Contains(o, "PA-LINUX1: now Debian 13.4.0 netinst") ||
		!strings.Contains(o, "the slot was not changed") {
		t.Errorf("output:\n%s", o)
	}
	if in.slots[1].Manifest == nil || in.slots[1].Manifest.Name != "debian" {
		t.Error("the slot was replaced without a yes")
	}
	if in.slot != "" {
		t.Error("the picked slot outlived the choice")
	}
}

// The input ends at the menu (no person): it stops, without an endless loop.
func TestMenuEndOfInput(t *testing.T) {
	in, _, _ := menuRun(t, t.TempDir())
	stdin = bufio.NewReader(strings.NewReader(""))
	t.Cleanup(func() { stdin = bufio.NewReader(os.Stdin) })
	if err := in.menu(); err != nil {
		t.Fatal(err)
	}
}
