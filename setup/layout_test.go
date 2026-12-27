package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const gb = 1000 * 1000 * 1000 // sticks are sold in decimal gigabytes

func TestNewPlanSizes(t *testing.T) {
	for _, c := range []struct {
		size  int64
		linux int
		parts int // Windows + Linux slots + PA-DATA
	}{
		{128 * gb, 3, 5},
		{128 * gb, 6, 8},
		{128 * gb, 0, 2},
		{64 * gb, 3, 5},
		{32 * gb, 3, 2}, // PA-WINDOWS (16 GiB) and PA-DATA: no room for a Linux slot
	} {
		p, err := NewPlan(c.size, c.linux)
		if err != nil {
			t.Fatalf("%d GB, %d Linux: %v", c.size/gb, c.linux, err)
		}
		if len(p.Parts) != c.parts {
			t.Errorf("%d GB, %d Linux: %d partitions, want %d", c.size/gb, c.linux, len(p.Parts), c.parts)
		}
		checkPlan(t, p)
	}
	if _, err := NewPlan(16*gb, 3); err == nil {
		t.Error("a 16 GB stick was accepted")
	}
	if _, err := NewPlan(128*gb, MaxLinuxSlots+1); err == nil {
		t.Error("too many Linux slots were accepted")
	}
}

func checkPlan(t *testing.T, p Plan) {
	t.Helper()
	if p.ExtStart != ImageZone {
		t.Errorf("extended partition at %d, want %d", p.ExtStart, ImageZone)
	}
	at := p.ExtStart
	for i, x := range p.Parts {
		if x.EBR != at || x.Start != x.EBR+ebrGap {
			t.Errorf("partition %d: EBR %d start %d, want EBR %d", i, x.EBR, x.Start, at)
		}
		if x.Start%mib != 0 || x.Size%mib != 0 {
			t.Errorf("partition %d not aligned to 1 MiB", i)
		}
		if len(x.Label) > 11 {
			t.Errorf("label %q longer than 11 characters", x.Label)
		}
		at = x.Start + x.Size
	}
	if at != p.ExtStart+p.ExtSize || at > p.DiskSize {
		t.Errorf("partitions end at %d; extended ends at %d, disk at %d", at, p.ExtStart+p.ExtSize, p.DiskSize)
	}
	last := p.Parts[len(p.Parts)-1]
	if last.Label != "PA-DATA" || last.FS != "exfat" || last.Size < minData {
		t.Errorf("last partition %+v, want PA-DATA, exFAT, at least 4 GiB", last)
	}
	if p.Parts[0].Label != "PA-WINDOWS" || p.Parts[0].FS != "fat32" || p.Parts[0].Size != WindowsSlotSize {
		t.Errorf("first partition %+v, want PA-WINDOWS, FAT32, 16 GiB", p.Parts[0])
	}
	for _, x := range p.Parts[1 : len(p.Parts)-1] {
		if x.Size != SlotSize || x.FS != "fat32" {
			t.Errorf("Linux slot %+v, want FAT32, 8 GiB", x)
		}
	}
}

// fakeStick writes a sparse image that looks like a written pocketagent ISO: the MBR of
// the hybrid image, the ISO 9660 volume descriptor and the POCKETAGENT boot sector.
func fakeStick(t *testing.T, size int64) *os.File {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "stick.img"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	s0 := make([]byte, sector)
	copy(s0, "boot code")
	copy(s0[tableAt:], entry{Boot: 0x80, Type: 0x00, Start: 64, Size: 3424256}.bytes())
	copy(s0[tableAt+16:], entry{Type: typeEFI, Start: 1000, Size: 8000}.bytes())
	copy(s0[tableAt+32:], entry{Type: typeFAT32, Start: 3424320, Size: 524288}.bytes())
	s0[510], s0[511] = 0x55, 0xaa
	pvd := make([]byte, 2048)
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	copy(pvd[40:], "POCKETAGENT                     ")
	bs := make([]byte, sector)
	copy(bs[0x47:], "POCKETAGENT")
	copy(bs[0x52:], "FAT32   ")
	for _, w := range []Write{{0, s0}, {16 * 2048, pvd}, {3424320 * sector, bs}} {
		if _, err := f.WriteAt(w.Data, w.At); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func sector0(t *testing.T, f *os.File) []byte {
	t.Helper()
	s := make([]byte, sector)
	if _, err := f.ReadAt(s, 0); err != nil {
		t.Fatal(err)
	}
	return s
}

func apply(t *testing.T, f *os.File, ws []Write) {
	t.Helper()
	for _, w := range ws {
		if _, err := f.WriteAt(w.Data, w.At); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLayoutWriteReadRestore(t *testing.T) {
	f := fakeStick(t, 128*gb)
	st, err := CheckStick(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Laid) != 0 || len(st.Orphan) != 0 {
		t.Fatalf("a fresh stick has partitions after the image: %+v", st)
	}
	orig := sector0(t, f)
	p, err := NewPlan(128*gb, 3)
	if err != nil {
		t.Fatal(err)
	}
	// Format the slots the way mkfs would label them, to read the labels back.
	for _, x := range p.Parts {
		bs := make([]byte, sector)
		if x.FS == "fat32" {
			copy(bs[0x47:], x.Label+strings.Repeat(" ", 11-len(x.Label)))
			copy(bs[0x52:], "FAT32   ")
		} else {
			copy(bs[3:], "EXFAT   ")
		}
		apply(t, f, []Write{{x.Start, bs}})
	}
	apply(t, f, append(p.EBRs(), Write{0, p.Sector0(orig)}))

	after := sector0(t, f)
	if !SameImageSlots(orig, after) {
		t.Fatal("slots 1 to 3 changed")
	}
	st, err = CheckStick(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Laid) != len(p.Parts) {
		t.Fatalf("found %d partitions, want %d", len(st.Laid), len(p.Parts))
	}
	for i, x := range st.Laid {
		w := p.Parts[i]
		if x.Start != w.Start || x.Size != w.Size || x.Type != w.Type || x.FS != w.FS {
			t.Errorf("partition %d: %+v, want %+v", i, x, w)
		}
	}
	if st.Laid[1].Label != "PA-LINUX1" {
		t.Errorf("label %q, want PA-LINUX1", st.Laid[1].Label)
	}

	// The image is written again: sector 0 is the image's own, slot 4 empty.
	apply(t, f, []Write{{0, orig}})
	st, err = CheckStick(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Laid) != 0 || len(st.Orphan) != len(p.Parts) {
		t.Fatalf("after rewriting the image: %d laid, %d found; want 0 and %d", len(st.Laid), len(st.Orphan), len(p.Parts))
	}
	if e := st.RestoreEntry(); int64(e.Start)*sector != p.ExtStart || int64(e.Size)*sector != p.ExtSize {
		t.Errorf("restore entry %+v, want the plan's extended partition", e)
	}
	apply(t, f, []Write{{0, SetSlot4(orig, st.RestoreEntry())}})
	if !bytes.Equal(sector0(t, f), after) {
		t.Error("restored sector 0 differs from the one the layout wrote")
	}
	if st, err = CheckStick(f); err != nil || len(st.Laid) != len(p.Parts) {
		t.Errorf("after restore: %v, %d partitions", err, len(st.Laid))
	}
}

// diskpart on Windows writes the table anew without the ISO's entry (type 0x00): what the
// owner's stick looked like after `pocketagent-setup layout` (2026-12-18).
func TestUnshuffleDiskpartTable(t *testing.T) {
	f := fakeStick(t, 128*gb)
	orig := sector0(t, f)
	p, err := NewPlan(128*gb, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range p.Parts {
		bs := make([]byte, sector)
		copy(bs[0x47:], x.Label+strings.Repeat(" ", 11-len(x.Label)))
		copy(bs[0x52:], "FAT32   ")
		apply(t, f, []Write{{x.Start, bs}})
	}
	apply(t, f, append(p.EBRs(), Write{0, p.Sector0(orig)}))
	good := sector0(t, f)

	if UnshuffleSlots(orig) != nil || UnshuffleSlots(good) != nil {
		t.Fatal("a table in order was taken for a shuffled one")
	}
	ext, ok := ExtendedAt(good)
	if !ok {
		t.Fatal("no extended partition at 8 GiB in the laid-out table")
	}
	// diskpart: slots 2, 3 and the extended partition move up, the boot flag goes.
	bad := append([]byte(nil), good...)
	copy(bad[tableAt:], entry{Type: typeEFI, Start: 1000, Size: 8000}.bytes())
	copy(bad[tableAt+16:], entry{Type: typeFAT32, Start: 3424320, Size: 524288}.bytes())
	copy(bad[tableAt+32:], entry{Type: 0x05, Start: ext.Start, Size: ext.Size}.bytes())
	copy(bad[tableAt+48:], make([]byte, 16))
	apply(t, f, []Write{{0, bad}})
	if e, ok := ExtendedAt(bad); !ok || e != ext {
		t.Errorf("extended partition in slot 3: %+v %v, want %+v", e, ok, ext)
	}

	st, err := CheckStick(f)
	if err != nil {
		t.Fatalf("the shuffled stick was refused: %v", err)
	}
	if st.Shuffled == nil {
		t.Fatal("the shuffled table was not noticed")
	}
	if !bytes.Equal(st.Shuffled, good) {
		t.Errorf("put right:\n% x\nwant:\n% x", st.Shuffled[tableAt:512], good[tableAt:512])
	}
	if len(st.Laid) != len(p.Parts) {
		t.Errorf("found %d partitions in the shuffled table, want %d", len(st.Laid), len(p.Parts))
	}
	apply(t, f, []Write{{0, st.Shuffled}})
	if st, err = CheckStick(f); err != nil || st.Shuffled != nil || len(st.Laid) != len(p.Parts) {
		t.Errorf("after putting it right: %v, shuffled %v, %d partitions", err, st.Shuffled != nil, len(st.Laid))
	}

	// Anything else stays untouched.
	other := append([]byte(nil), bad...)
	copy(other[tableAt+48:], entry{Type: 0x83, Start: 1, Size: 1}.bytes())
	if UnshuffleSlots(other) != nil {
		t.Error("a table with an unknown partition was rearranged")
	}
}

func TestCheckStickRefuses(t *testing.T) {
	cases := map[string]func(f *os.File, s0 []byte){
		"no ISO": func(f *os.File, _ []byte) { apply(t, f, []Write{{16*2048 + 1, []byte("XXXXX")}}) },
		"other ISO": func(f *os.File, _ []byte) {
			apply(t, f, []Write{{16*2048 + 40, []byte("DEBIAN                          ")}})
		},
		"slot 3 not POCKETAGENT": func(f *os.File, _ []byte) { apply(t, f, []Write{{3424320*sector + 0x47, []byte("OTHER      ")}}) },
		"slot 4 used": func(f *os.File, s0 []byte) {
			apply(t, f, []Write{{0, SetSlot4(s0, entry{Type: 0x83, Start: 20000000, Size: 1000})}})
		},
		"extended elsewhere": func(f *os.File, s0 []byte) {
			apply(t, f, []Write{{0, SetSlot4(s0, entry{Type: typeExtended, Start: 20000000, Size: 1000})}})
		},
		"slot 3 beyond the image zone": func(f *os.File, s0 []byte) {
			s := append([]byte(nil), s0...)
			copy(s[tableAt+32:], entry{Type: typeFAT32, Start: 3424320, Size: uint32(ImageZone / sector)}.bytes())
			apply(t, f, []Write{{0, s}})
		},
		"no MBR": func(f *os.File, _ []byte) { apply(t, f, []Write{{510, []byte{0, 0}}}) },
	}
	for name, spoil := range cases {
		f := fakeStick(t, 32*gb)
		spoil(f, sector0(t, f))
		if _, err := CheckStick(f); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAlignedReader(t *testing.T) {
	data := make([]byte, 4*sector)
	for i := range data {
		data[i] = byte(i % 251)
	}
	r := alignedReader{bytes.NewReader(data)}
	p := make([]byte, 700)
	if _, err := r.ReadAt(p, 300); err != nil || !bytes.Equal(p, data[300:1000]) {
		t.Errorf("unaligned read: %v", err)
	}
	if _, err := r.ReadAt(p, 4*sector-100); err == nil {
		t.Error("a read past the end succeeded")
	}
}

func TestDiskpartScript(t *testing.T) {
	p, _ := NewPlan(64*gb, 1)
	got := p.DiskpartScript(2)
	want := `select disk 2
create partition extended offset=8388608
create partition logical size=16384
format fs=fat32 quick label=PA-WINDOWS
assign
create partition logical size=8192
format fs=fat32 quick label=PA-LINUX1
assign
create partition logical
format fs=exfat quick label=PA-DATA
assign
`
	if got != want {
		t.Errorf("diskpart script:\n%s\nwant:\n%s", got, want)
	}
}

func TestVaultCopy(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "vault")
	if tr, err := readTree(dir); err != nil || len(tr) != 0 {
		t.Fatalf("missing vault: %v, %d files", err, len(tr))
	}
	if err := writeTree(dir, map[string][]byte{"identity.age": []byte("a"), filepath.Join("secrets", "claude.age"): []byte("b")}); err != nil {
		t.Fatal(err)
	}
	before, err := readTree(dir)
	if err != nil || len(before) != 2 {
		t.Fatalf("%v, %d files", err, len(before))
	}
	os.WriteFile(filepath.Join(dir, "identity.age"), []byte("changed"), 0o600)
	after, _ := readTree(dir)
	if sameTree(before, after) {
		t.Error("a changed vault looks the same")
	}
	writeTree(dir, before)
	after, _ = readTree(dir)
	if !sameTree(before, after) {
		t.Error("the vault was not written back")
	}
}

// A stick laid out before PA-WINDOWS grew to 16 GiB: every slot 8 GiB.
func oldPlan(diskSize int64) Plan {
	end := diskSize / mib * mib
	p := Plan{DiskSize: diskSize, ExtStart: ImageZone, ExtSize: end - ImageZone}
	at := p.ExtStart
	for _, l := range []string{"PA-WINDOWS", "PA-LINUX1", "PA-LINUX2", "PA-LINUX3"} {
		p.Parts = append(p.Parts, Part{Label: l, Type: typeFAT32, FS: "fat32", EBR: at, Start: at + ebrGap, Size: SlotSize})
		at += ebrGap + SlotSize
	}
	p.Parts = append(p.Parts, Part{Label: "PA-DATA", Type: typeExFAT, FS: "exfat", EBR: at, Start: at + ebrGap, Size: end - at - ebrGap})
	return p
}

// formatParts writes boot sectors as mkfs would, so the labels can be read back.
func formatParts(t *testing.T, f *os.File, p Plan) {
	t.Helper()
	for _, x := range p.Parts {
		bs := make([]byte, sector)
		if x.FS == "fat32" {
			copy(bs[0x47:], x.Label+strings.Repeat(" ", 11-len(x.Label)))
			copy(bs[0x52:], "FAT32   ")
		} else {
			copy(bs[3:], "EXFAT   ")
		}
		apply(t, f, []Write{{x.Start, bs}})
	}
}

// layout over an old layout: the small PA-WINDOWS is found, and the new layout written
// over it (as on Linux, and on Windows after slot 4 was emptied) leaves the image's slots
// alone and gives PA-WINDOWS 16 GiB.
func TestRedoOverOldLayout(t *testing.T) {
	f := fakeStick(t, 256*gb)
	orig := sector0(t, f)
	old := oldPlan(256 * gb)
	formatParts(t, f, old)
	apply(t, f, append(old.EBRs(), Write{0, old.Sector0(orig)}))
	sec0 := sector0(t, f)
	st, err := CheckStick(f)
	if err != nil {
		t.Fatal(err)
	}
	small, ok := SmallWindowsSlot(st.Laid)
	if !ok || small.Size != SlotSize {
		t.Fatalf("the 8 GiB PA-WINDOWS was not found: %+v", st.Laid)
	}

	// Windows' route: slot 4 emptied first; the old chain is still found, as orphans.
	apply(t, f, []Write{{0, SetSlot4(sec0, entry{})}})
	if st, err = CheckStick(f); err != nil || len(st.Orphan) != len(old.Parts) {
		t.Fatalf("after emptying slot 4: %v, %+v", err, st)
	}

	p, err := NewPlan(256*gb, 3)
	if err != nil {
		t.Fatal(err)
	}
	formatParts(t, f, p)
	apply(t, f, append(p.EBRs(), Write{0, p.Sector0(sec0)}))
	if !SameImageSlots(orig, sector0(t, f)) {
		t.Fatal("slots 1 to 3 changed")
	}
	st, err = CheckStick(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Laid) != len(p.Parts) {
		t.Fatalf("found %d partitions, want %d", len(st.Laid), len(p.Parts))
	}
	for i, x := range st.Laid {
		w := p.Parts[i]
		if x.Start != w.Start || x.Size != w.Size || x.FS != w.FS {
			t.Errorf("partition %d: %+v, want %+v", i, x, w)
		}
	}
	if _, ok := SmallWindowsSlot(st.Laid); ok {
		t.Error("the new PA-WINDOWS is still too small")
	}
	if st.Laid[0].Size != WindowsSlotSize || st.Laid[1].Label != "PA-LINUX1" {
		t.Errorf("new layout: %+v", st.Laid)
	}
}
