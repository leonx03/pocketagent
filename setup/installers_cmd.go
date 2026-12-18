// pocketagent-setup installers: put installers on the stick's slots (decision 0007).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/term"
)

var (
	editionFlag = flag.String("edition", "", "")
	slotFlag    = flag.String("slot", "", "")
	sumFlag     = flag.String("sha256", "", "")
	urlFlag     = flag.String("url", "", "")
	sumsFlag    = flag.String("sums", "", "")
)

// The default set: what `pocketagent-setup installers` offers, in this order.
var defaultInstallers = []string{"windows", "ubuntu", "debian", "omarchy"}

// slotRoom is what an 8 GiB FAT32 slot holds, less the file system's own tables.
const slotRoom = SlotSize - 64*mib

// volumes finds the stick's own partitions by label, mounting them when needed.
type volumes interface {
	// Find returns the folder where the partition with this label is mounted, or
	// errNoVolume when the stick has none.
	Find(label string) (string, error)
	// Close unmounts what Find mounted.
	Close()
}

var errNoVolume = errors.New("no such partition on the stick")

// mountISO opens an ISO read-only and returns its folder and how to close it; per
// operating system, replaced in tests.
var mountISO = osMountISO

const installersUsage = `usage:
  pocketagent-setup installers                   what is on the stick; offer the missing ones
  pocketagent-setup installers list              the installers it knows, and how each is checked
  pocketagent-setup installers get NAME          download the current release, verify it, put it in a slot
  pocketagent-setup installers add NAME FILE     an ISO you downloaded yourself (Windows): verify, put in a slot
  pocketagent-setup installers add NAME --url URL --sha256 HASH|--sums URL
                                                 any other official ISO; you confirm the source
  pocketagent-setup installers check             check every ISO and slot again
Options: --edition E (ubuntu: desktop|server, debian: netinst|dvd), --slot PA-LINUXn`

func cmdInstallers(stick string, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	if sub == "list" {
		printCatalog(os.Stdout)
		return nil
	}
	switch sub {
	case "", "status", "slots", "get", "add", "check":
	default:
		return errors.New(installersUsage)
	}
	vols, err := openVolumes(stick)
	if err != nil {
		return err
	}
	defer vols.Close()
	data, err := vols.Find("PA-DATA")
	if errors.Is(err, errNoVolume) {
		return errors.New("the stick has no PA-DATA partition yet: run `pocketagent-setup layout` first (decision 0003)")
	}
	if err != nil {
		return err
	}
	isos := filepath.Join(data, "isos")
	if err := os.MkdirAll(isos, 0o755); err != nil {
		return err
	}
	slots, err := findSlots(vols)
	if err != nil {
		return err
	}
	c := &http.Client{Timeout: 0}
	in := &installRun{client: c, src: officialSource, isos: isos, slots: slots, out: os.Stdout}

	switch sub {
	case "", "status":
		in.status()
		if sub == "" && term.IsTerminal(int(os.Stdin.Fd())) {
			return in.guided()
		}
		return nil
	case "get":
		if len(args) < 2 {
			return errors.New("usage: pocketagent-setup installers get NAME... (see: installers list)")
		}
		for _, name := range args[1:] {
			if err := in.get(name); err != nil {
				return err
			}
		}
		return nil
	case "add":
		if len(args) == 2 && *urlFlag != "" {
			return in.addURL(args[1], *urlFlag)
		}
		if len(args) != 3 {
			return errors.New(installersUsage)
		}
		return in.addFile(args[1], args[2], *sumFlag)
	case "check":
		return in.check()
	case "slots":
		in.porcelain()
	}
	return nil
}

// porcelain lists the filled slots for the stick's menu (pa-installers), one per line:
// LABEL|NAME|SECURE_BOOT|BOOT_LOADER|TITLE.
func (in *installRun) porcelain() {
	for _, s := range in.slots {
		if s.Manifest == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.Dir, GrubFile)); err != nil {
			continue
		}
		clean := func(x string) string { return strings.ReplaceAll(oneLine(x), "|", "/") }
		fmt.Fprintf(in.out, "%s|%s|%s|%s|%s\n", s.Label, clean(s.Manifest.Name), yesNo(s.Manifest.SecureBoot),
			clean(s.Manifest.BootLoader), clean(s.Manifest.Title))
	}
}

func printCatalog(w io.Writer) {
	fmt.Fprintln(w, "Installers pocketagent-setup knows (docs/decisions/0007-installers.md):")
	fmt.Fprintln(w)
	for _, i := range catalog {
		how := "downloaded by pocketagent-setup from the official source, checksum and signature checked"
		if i.Resolve == nil {
			how = "you download the ISO from " + i.Home + "; its SHA-256 from that page is checked"
		}
		sb := "starts with Secure Boot on"
		if !i.SecureBoot {
			sb = "needs Secure Boot OFF (the project says so); the menu warns, you decide"
		}
		ed := ""
		if len(i.Editions) > 0 {
			ed = " (editions: " + strings.Join(i.Editions, ", ") + ")"
		}
		fmt.Fprintf(w, "  %-8s %s%s\n           %s\n           %s\n", i.Name, i.Title, ed, how, sb)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Anything else: installers add NAME --url URL --sha256 HASH, after you checked the source.")
}

// findSlots finds the installer slots of the layout and what each holds.
func findSlots(vols volumes) ([]Slot, error) {
	labels := []string{"PA-WINDOWS"}
	for i := 1; i <= MaxLinuxSlots; i++ {
		labels = append(labels, fmt.Sprintf("PA-LINUX%d", i))
	}
	var slots []Slot
	for _, l := range labels {
		dir, err := vols.Find(l)
		if errors.Is(err, errNoVolume) {
			continue
		}
		if err != nil {
			return nil, err
		}
		slots = append(slots, readSlot(l, dir))
	}
	return slots, nil
}

func readSlot(label, dir string) Slot {
	s := Slot{Label: label, Dir: dir}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !fsOwn(e.Name()) {
			s.Files++
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, ManifestFile)); err == nil {
		if m, err := ParseManifest(b); err == nil {
			s.Manifest = &m
		}
	}
	return s
}

// fsOwn: entries the file system or the operating system keeps at a drive's root.
func fsOwn(name string) bool {
	switch strings.ToLower(name) {
	case "system volume information", "$recycle.bin", ".fseventsd", ".spotlight-v100", ".trashes", "lost+found":
		return true
	}
	return false
}

type installRun struct {
	client *http.Client
	src    Source
	isos   string
	slots  []Slot
	out    io.Writer
}

func (in *installRun) status() {
	fmt.Fprintln(in.out, "Installer slots on this stick:")
	if len(in.slots) == 0 {
		fmt.Fprintln(in.out, "  none: run `pocketagent-setup layout` first")
	}
	for _, s := range in.slots {
		switch {
		case s.Manifest != nil:
			sb := "Secure Boot on"
			if !s.Manifest.SecureBoot {
				sb = "needs Secure Boot off"
			}
			fmt.Fprintf(in.out, "  %-11s %s (%s, written %s)\n", s.Label, s.Manifest.Title, sb, s.Manifest.Written)
		case s.Files > 0:
			fmt.Fprintf(in.out, "  %-11s holds files pocketagent-setup did not put there\n", s.Label)
		default:
			fmt.Fprintf(in.out, "  %-11s empty\n", s.Label)
		}
	}
	isos, _ := filepath.Glob(filepath.Join(in.isos, "*.iso"))
	if len(isos) > 0 {
		fmt.Fprintln(in.out, "\nISOs kept on PA-DATA (isos/):")
		for _, f := range isos {
			fmt.Fprintf(in.out, "  %s\n", filepath.Base(f))
		}
	}
}

func (in *installRun) holds(name string) bool {
	for _, s := range in.slots {
		if s.Manifest != nil && s.Manifest.Name == name {
			return true
		}
	}
	return false
}

// guided offers each installer of the default set that is not on the stick yet.
func (in *installRun) guided() error {
	fmt.Fprintln(in.out)
	for _, name := range defaultInstallers {
		if in.holds(name) {
			continue
		}
		inst, _ := findInstaller(name)
		if inst.Resolve == nil {
			if err := in.guidedManual(inst); err != nil {
				return err
			}
			continue
		}
		if !inst.SecureBoot {
			fmt.Fprintf(in.out, "Note: %s's installer only starts with Secure Boot off. The stick never changes\n"+
				"that; on each machine you decide whether to switch it off in the firmware.\n", inst.Title)
		}
		if yes(fmt.Sprintf("Download %s and put it on the stick?", inst.Title)) {
			if err := in.get(name); err != nil {
				return err
			}
		}
		fmt.Fprintln(in.out)
	}
	return nil
}

func (in *installRun) guidedManual(inst Installer) error {
	fmt.Fprintf(in.out, "%s: download the ISO yourself, in your browser, from Microsoft:\n  %s\n", inst.Title, inst.Home)
	fmt.Fprintln(in.out, "Pick the edition and the language you want. Below the download button the page")
	fmt.Fprintln(in.out, "shows the SHA-256 of each ISO (\"Verify your download\"): you need it next.")
	fmt.Fprint(in.out, "Path of the downloaded ISO (Enter skips): ")
	line, _ := stdin.ReadString('\n')
	p := strings.Trim(strings.TrimSpace(line), `"'`)
	if p == "" {
		fmt.Fprintln(in.out)
		return nil
	}
	return in.addFile(inst.Name, p, "")
}

// get downloads the current release of a catalog installer and puts it in a slot.
func (in *installRun) get(name string) error {
	inst, ok := findInstaller(name)
	if !ok {
		return fmt.Errorf("unknown installer %q; see: pocketagent-setup installers list", name)
	}
	if inst.Resolve == nil {
		return fmt.Errorf("%s is not downloaded by this tool: download the ISO from %s and run\n  pocketagent-setup installers add %s FILE", inst.Title, inst.Home, name)
	}
	edition := *editionFlag
	if edition == "" && len(inst.Editions) > 0 {
		edition = inst.Editions[0]
	}
	fmt.Fprintf(in.out, "Looking up the current %s at its official source...\n", inst.Title)
	rel, err := inst.Resolve(in.client, in.src, edition)
	if err != nil {
		return err
	}
	fmt.Fprintf(in.out, "%s\n  %s\n", rel.Title, rel.URL)
	for _, v := range rel.Verified {
		fmt.Fprintf(in.out, "  %s\n", v)
	}
	iso := filepath.Join(in.isos, rel.ISO)
	if err := in.fetch(rel, iso); err != nil {
		return err
	}
	if rel.SigURL != "" {
		fmt.Fprintln(in.out, "Checking the ISO's own signature...")
		sig, err := httpGet(in.client, rel.SigURL, 64<<10)
		if err != nil {
			return err
		}
		f, err := os.Open(iso)
		if err != nil {
			return err
		}
		signer, err := checkSignature(rel.SigKey, f, sig)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w; the ISO stays in isos/ but is not put in a slot", rel.ISO, err)
		}
		rel.Verified = append(rel.Verified[:len(rel.Verified)-1], "signature on the ISO by "+signer)
		rel.Keep[rel.ISO+".sig"] = sig
	}
	if err := in.record(rel); err != nil {
		return err
	}
	return in.writeSlot(inst, rel, iso)
}

// fetch downloads rel to iso, or checks the copy already there.
func (in *installRun) fetch(rel Release, iso string) error {
	if _, err := os.Stat(iso); err == nil {
		fmt.Fprintf(in.out, "%s is already on PA-DATA; checking it...\n", rel.ISO)
		if err := verifyFile(iso, rel.SHA256); err == nil {
			return nil
		}
		fmt.Fprintln(in.out, "It does not match the published checksum; downloading it again.")
		if err := os.Remove(iso); err != nil {
			return err
		}
	}
	fmt.Fprintf(in.out, "Downloading to %s (it can be stopped and resumed)...\n", iso)
	return download(in.client, rel.URL, iso, rel.SHA256, in.out)
}

// record keeps the checksum, its source and how it was verified next to the ISO.
func (in *installRun) record(rel Release) error {
	files := map[string][]byte{
		rel.ISO + ".sha256": []byte(rel.SHA256 + "  " + rel.ISO + "\n"),
		rel.ISO + ".source.txt": []byte(fmt.Sprintf("%s\nfrom: %s\nchecked: %s\n%s\n", rel.Title, rel.URL,
			time.Now().Format("2006-01-02"), strings.Join(rel.Verified, "\n"))),
	}
	for k, v := range rel.Keep {
		if k != rel.ISO+".sha256" {
			files[k] = v
		}
	}
	for k, v := range files {
		if err := os.WriteFile(filepath.Join(in.isos, k), v, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// addFile takes an ISO the person downloaded: checks its SHA-256 against the one the
// project's page shows, keeps a copy on PA-DATA and puts it in a slot.
func (in *installRun) addFile(name, file, sum string) error {
	inst, ok := findInstaller(name)
	if !ok {
		if !validName.MatchString(name) {
			return fmt.Errorf("a name for an installer: lower-case letters, digits and -, not %q", name)
		}
		inst = Installer{Name: name, Title: name}
	}
	if sum == "" {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return errors.New("pass --sha256 HASH: the checksum the project's download page shows")
		}
		where := "the project's download page"
		if inst.Windows {
			where = "Microsoft's download page, for the language you picked"
		}
		fmt.Fprintf(in.out, "Paste the SHA-256 that %s shows: ", where)
		line, _ := stdin.ReadString('\n')
		sum = line
	}
	want, err := NormalizeSum(sum)
	if err != nil {
		return err
	}
	fmt.Fprintf(in.out, "Checking %s (a minute for a big ISO)...\n", file)
	if err := verifyFile(file, want); err != nil {
		return fmt.Errorf("%w: this is not the file the page describes; it is not used", err)
	}
	base := filepath.Base(file)
	iso := filepath.Join(in.isos, base)
	if !sameFile(file, iso) {
		fmt.Fprintf(in.out, "Copying it to PA-DATA (isos/%s)...\n", base)
		if err := copyFile(file, iso); err != nil {
			return err
		}
		if err := verifyFile(iso, want); err != nil {
			os.Remove(iso)
			return fmt.Errorf("the copy on the stick does not match: %w", err)
		}
	}
	title := inst.Title + " (" + strings.TrimSuffix(base, filepath.Ext(base)) + ")"
	rel := Release{Name: inst.Name, Title: title, ISO: base, URL: "a file you downloaded: " + file, SHA256: want,
		Verified: []string{"SHA-256 typed or pasted by the person, from " + orHome(inst)}}
	if err := in.record(rel); err != nil {
		return err
	}
	return in.writeSlot(inst, rel, iso)
}

func orHome(i Installer) string {
	if i.Home != "" {
		return i.Home
	}
	return "the project's download page"
}

// addURL is the last route: an ISO the catalog does not know (or a newer one), from a URL
// an agent or the person found. The person confirms the source by typing its host name.
func (in *installRun) addURL(name, raw string) error {
	inst, ok := findInstaller(name)
	if !ok {
		if !validName.MatchString(name) {
			return fmt.Errorf("a name for an installer: lower-case letters, digits and -, not %q", name)
		}
		inst = Installer{Name: name, Title: name}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New("the URL must be https://...")
	}
	iso := path.Base(u.Path)
	if !strings.HasSuffix(strings.ToLower(iso), ".iso") || strings.ContainsAny(iso, `\/:`) {
		return errors.New("the URL must end in a file name ending in .iso")
	}
	var want, from string
	var keep map[string][]byte
	switch {
	case *sumFlag != "":
		if want, err = NormalizeSum(*sumFlag); err != nil {
			return err
		}
		from = "SHA-256 given with --sha256"
	case *sumsFlag != "":
		su, err := url.Parse(*sumsFlag)
		if err != nil || su.Scheme != "https" {
			return errors.New("--sums must be an https:// URL")
		}
		b, err := httpGet(in.client, *sumsFlag, 1<<20)
		if err != nil {
			return err
		}
		if want, err = sumFor(b, iso, true); err != nil {
			return err
		}
		from = "SHA-256 from " + *sumsFlag
		keep = map[string][]byte{iso + "." + path.Base(su.Path): b}
	default:
		return errors.New("pass --sha256 HASH or --sums URL: the checksum the project publishes")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || *stdinFlag {
		return errors.New("confirming the source of an installer needs a person at a terminal")
	}
	fmt.Fprintf(in.out, "\nDownload:  %s\nChecksum:  %s\n  (%s)\n\n", raw, want, from)
	fmt.Fprintln(in.out, "Only go on if this is the project's own, official download site. No signature")
	fmt.Fprintln(in.out, "is checked on this route: the checksum is only as good as the page it came from.")
	fmt.Fprintf(in.out, "Type the host name, %s, to confirm the source: ", u.Hostname())
	line, _ := stdin.ReadString('\n')
	if !strings.EqualFold(strings.TrimSpace(line), u.Hostname()) {
		return errors.New("stopped; nothing was downloaded")
	}
	rel := Release{Name: inst.Name, Title: inst.Title + " (" + strings.TrimSuffix(iso, ".iso") + ")", ISO: iso, URL: raw,
		SHA256: want, Verified: []string{from + "; source confirmed by the person, no signature"}, Keep: keep}
	dest := filepath.Join(in.isos, iso)
	if err := in.fetch(rel, dest); err != nil {
		return err
	}
	if err := in.record(rel); err != nil {
		return err
	}
	return in.writeSlot(inst, rel, dest)
}

// check verifies every kept ISO against its recorded checksum, and lists the slots.
func (in *installRun) check() error {
	sums, _ := filepath.Glob(filepath.Join(in.isos, "*.iso.sha256"))
	sort.Strings(sums)
	bad := 0
	for _, s := range sums {
		b, err := os.ReadFile(s)
		if err != nil {
			return err
		}
		iso := strings.TrimSuffix(s, ".sha256")
		want, err := sumFor(b, filepath.Base(iso), true)
		if err == nil {
			err = verifyFile(iso, want)
		}
		if err != nil {
			fmt.Fprintf(in.out, "FAIL  %s: %v\n", filepath.Base(iso), err)
			bad++
		} else {
			fmt.Fprintf(in.out, "ok    %s\n", filepath.Base(iso))
		}
	}
	for _, s := range in.slots {
		if s.Manifest == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.Dir, GrubFile)); err != nil {
			fmt.Fprintf(in.out, "FAIL  %s: unfinished (no %s); put the installer in again\n", s.Label, GrubFile)
			bad++
			continue
		}
		fmt.Fprintf(in.out, "ok    %s: %s\n", s.Label, s.Manifest.Title)
	}
	if bad > 0 {
		return fmt.Errorf("%d problem(s) found", bad)
	}
	return nil
}

// writeSlot copies the ISO's files into a slot, splits install.wim for Windows, checks the
// boot loader's signature and writes the manifest last, so a slot that was not finished
// is never offered in the boot menu.
func (in *installRun) writeSlot(inst Installer, rel Release, iso string) error {
	slot, err := chooseSlot(in.slots, inst.Name, inst.Windows, *slotFlag)
	if err != nil {
		return err
	}
	src, done, err := mountISO(iso)
	if err != nil {
		return fmt.Errorf("cannot open the ISO: %w", err)
	}
	defer done()
	files := map[string]int64{}
	err = filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Type().IsRegular() {
			info, err := e.Info()
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			files[filepath.ToSlash(rel)] = info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	split, err := checkFiles(files, inst.Windows, slotRoom)
	if err != nil {
		return err
	}
	if inst.Windows && os.Getenv("POCKETAGENT_TEST_SPLIT") == "1" {
		split = true // scripts/test-installers.sh: split a small install.wim too
	}
	if slot.Files > 0 {
		what := "files pocketagent-setup did not put there"
		if slot.Manifest != nil {
			what = slot.Manifest.Title
		}
		if !confirm(fmt.Sprintf("%s holds %s. Replace it with %s?", slot.Label, what, rel.Title)) {
			return errors.New("stopped; the slot was not changed (the ISO stays on PA-DATA)")
		}
	}
	fmt.Fprintf(in.out, "Writing %s to %s...\n", rel.Title, slot.Label)
	if err := clearDir(slot.Dir); err != nil {
		return err
	}
	var names []string
	for rel := range files {
		names = append(names, rel)
	}
	sort.Strings(names)
	for i, rel := range names {
		if split && isWindowsImage(rel) {
			continue
		}
		fmt.Fprintf(in.out, "\r  %d of %d files   ", i+1, len(names))
		if err := copyFile(filepath.Join(src, filepath.FromSlash(rel)), filepath.Join(slot.Dir, filepath.FromSlash(rel))); err != nil {
			return err
		}
	}
	fmt.Fprintln(in.out)
	if split {
		wim, _ := lookupFold(files, "sources/install.wim")
		fmt.Fprintln(in.out, "Splitting install.wim into parts under 4 GiB (several minutes)...")
		dst := filepath.Join(slot.Dir, filepath.FromSlash(path.Dir(wim)), "install.swm")
		// install.wim may be the only file in sources/, so the copy made no folder.
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := splitWIM(filepath.Join(src, filepath.FromSlash(wim)), dst); err != nil {
			return err
		}
	}
	m := Manifest{Name: inst.Name, Title: rel.Title, ISO: rel.ISO, SHA256: rel.SHA256,
		Verified: strings.Join(rel.Verified, "; "), Written: time.Now().Format("2006-01-02")}
	m.SecureBoot, m.BootLoader = bootLoaderOf(slot.Dir)
	if err := os.WriteFile(filepath.Join(slot.Dir, ManifestFile), []byte(m.String()), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(slot.Dir, GrubFile), []byte(m.Grub()), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(in.out, "Done: %s is in %s.\n", rel.Title, slot.Label)
	fmt.Fprintf(in.out, "  Boot loader: %s\n", m.BootLoader)
	if !m.SecureBoot {
		fmt.Fprintln(in.out, "  It starts only with Secure Boot off. pocketagent's boot menu says so; the stick never changes it.")
	} else if strings.Contains(m.BootLoader, "Windows UEFI CA 2023") && !strings.Contains(m.BootLoader, "PCA 2011") {
		fmt.Fprintln(in.out, "  Signed with Microsoft's 2023 CA only: machines whose firmware lacks it refuse it (docs/hardware.md).")
	}
	for i := range in.slots {
		if in.slots[i].Label == slot.Label {
			in.slots[i] = readSlot(slot.Label, slot.Dir)
		}
	}
	return nil
}

// bootLoaderOf reads the slot's EFI/BOOT/BOOTX64.EFI and says whether an ordinary PC
// starts it with Secure Boot on.
func bootLoaderOf(dir string) (bool, string) {
	p, ok := findFold(dir, "EFI", "BOOT", "BOOTX64.EFI")
	if !ok {
		return false, "none found (EFI/BOOT/BOOTX64.EFI is missing)"
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false, "unreadable: " + err.Error()
	}
	cas, err := efiSigners(b)
	if err != nil {
		return false, "not a valid boot loader: " + err.Error()
	}
	if len(cas) == 0 {
		return false, "unsigned, or not signed by Microsoft"
	}
	return true, "signed through " + strings.Join(cas, ", ")
}

// findFold finds a path under dir, ignoring case (FAT32 and ISO 9660 differ).
func findFold(dir string, parts ...string) (string, bool) {
	cur := dir
	for _, want := range parts {
		entries, err := os.ReadDir(cur)
		if err != nil {
			return "", false
		}
		found := ""
		for _, e := range entries {
			if strings.EqualFold(e.Name(), want) {
				found = e.Name()
				break
			}
		}
		if found == "" {
			return "", false
		}
		cur = filepath.Join(cur, found)
	}
	return cur, true
}

// clearDir empties a slot, leaving what the file system keeps at its root.
// clearDir empties a slot for a new installer. It keeps the file system's own folders, and
// an autounattend.xml that pocketagent-setup windows wrote (decision 0009): the person's
// choices for a fresh Windows outlive a newer Windows in the slot.
func clearDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if fsOwn(e.Name()) || keepAnswerFile(dir, e) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// keepAnswerFile reports whether e is an answer file of ours: a regular file named
// autounattend.xml (in any case) that carries the marker of pocketagent-setup windows.
func keepAnswerFile(dir string, e os.DirEntry) bool {
	if !strings.EqualFold(e.Name(), AnswerFileName) || !e.Type().IsRegular() {
		return false
	}
	content, err := os.ReadFile(filepath.Join(dir, e.Name()))
	return err == nil && IsOurAnswerFile(content)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func sameFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// confirm asks a yes/no question that defaults to no. Without a terminal: no.
func confirm(q string) bool {
	if *stdinFlag || !term.IsTerminal(int(os.Stdin.Fd())) {
		return false
	}
	fmt.Print(q + " [y/N] ")
	line, _ := stdin.ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes" || a == "j" || a == "ja"
}
