// The stick layout of decision 0003: the free space after the image becomes an extended
// partition (MBR slot 4) with FAT32 installer slots and an exFAT data partition.
//
// This file is the pure part: the plan, the partition table bytes, and the checks that a
// disk is a pocketagent stick. Writing and formatting are per operating system, in
// layout_linux.go and layout_windows.go; the command is in layout_cmd.go.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	sector = 512
	mib    = 1 << 20
	gib    = 1 << 30

	// ImageZone is the start of the stick that belongs to the image: the ISO, its EFI
	// partition and the POCKETAGENT partition. The layout never writes there, apart
	// from MBR slot 4 in sector 0.
	ImageZone = 8 * gib
	// SlotSize is the size of one Linux installer slot.
	SlotSize = 8 * gib
	// WindowsSlotSize is the size of PA-WINDOWS: Windows 11's ISO outgrew 8 GiB (26H2:
	// 8.9 GB, its files 8.28 GiB), so it gets room for a few more releases.
	WindowsSlotSize = 16 * gib
	// ebrGap is the room between an extended boot record and its partition: one MiB,
	// so every partition starts aligned.
	ebrGap = mib
	// minData is the smallest PA-DATA the tool makes.
	minData = 4 * gib
	// DefaultLinuxSlots is the number of Linux installer slots on a stick big enough.
	DefaultLinuxSlots = 3
	// MaxLinuxSlots keeps the chain of logical partitions short.
	MaxLinuxSlots = 6

	typeEmpty    = 0x00
	typeExtended = 0x0f // extended, LBA
	typeExtChain = 0x05 // link to the next EBR inside the extended partition
	typeFAT32    = 0x0c // FAT32, LBA
	typeExFAT    = 0x07 // exFAT (and NTFS) share this MBR type
	typeEFI      = 0xef

	// isoOffset is where slot 1 of every pocketagent image starts: xorriso's partition
	// offset (16 blocks of 2048 bytes), where a second ISO 9660 superblock lets Linux
	// mount the image as partition 1.
	isoOffset = 64
)

// Part is one logical partition in the plan.
type Part struct {
	Label string // file system label, at most 11 characters
	Type  byte   // MBR partition type
	FS    string // "fat32" or "exfat"
	EBR   int64  // byte offset of its extended boot record
	Start int64  // byte offset of the partition
	Size  int64  // bytes
}

// Plan is the layout for one stick.
type Plan struct {
	DiskSize int64
	ExtStart int64 // the extended partition: from ImageZone ...
	ExtSize  int64 // ... to the last whole MiB of the disk
	Parts    []Part
}

// NewPlan lays out a disk of diskSize bytes with linux Linux installer slots. It uses
// fewer Linux slots when they do not fit (a 32 GB stick gets one), and refuses a stick
// without room for the Windows slot and PA-DATA.
func NewPlan(diskSize int64, linux int) (Plan, error) {
	if linux < 0 || linux > MaxLinuxSlots {
		return Plan{}, fmt.Errorf("Linux slots: 0 to %d, not %d", MaxLinuxSlots, linux)
	}
	end := diskSize / mib * mib
	p := Plan{DiskSize: diskSize, ExtStart: ImageZone, ExtSize: end - ImageZone}
	fits := func(linux int) bool {
		return ebrGap+WindowsSlotSize+int64(linux)*(ebrGap+SlotSize)+ebrGap+minData <= p.ExtSize
	}
	for linux > 0 && !fits(linux) {
		linux--
	}
	if !fits(0) {
		return Plan{}, fmt.Errorf("the stick is %s: too small for the Windows slot and PA-DATA; use a stick of 32 GB or more", human(diskSize))
	}
	at := p.ExtStart
	add := func(label string, size int64) {
		p.Parts = append(p.Parts, Part{Label: label, Type: typeFAT32, FS: "fat32", EBR: at, Start: at + ebrGap, Size: size})
		at += ebrGap + size
	}
	add("PA-WINDOWS", WindowsSlotSize)
	for i := 1; i <= linux; i++ {
		add(fmt.Sprintf("PA-LINUX%d", i), SlotSize)
	}
	p.Parts = append(p.Parts, Part{Label: "PA-DATA", Type: typeExFAT, FS: "exfat", EBR: at, Start: at + ebrGap, Size: end - at - ebrGap})
	return p, nil
}

// SmallWindowsSlot finds a PA-WINDOWS smaller than WindowsSlotSize among the partitions of
// a laid-out stick: a layout made before Windows 11 outgrew 8 GiB.
func SmallWindowsSlot(parts []Part) (Part, bool) {
	for _, x := range parts {
		if x.Label == "PA-WINDOWS" && x.Size < WindowsSlotSize {
			return x, true
		}
	}
	return Part{}, false
}

// String describes the plan for the person who has to say yes to it.
func (p Plan) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "  %-12s %-6s %10s %10s\n", "Partition", "Type", "Start", "Size")
	fmt.Fprintf(&b, "  %-12s %-6s %10s %10s   (unchanged: the image and the vault)\n", "image zone", "", "0", human(ImageZone))
	for _, x := range p.Parts {
		fmt.Fprintf(&b, "  %-12s %-6s %10s %10s\n", x.Label, x.FS, human(x.Start), human(x.Size))
	}
	return b.String()
}

func human(n int64) string {
	if n >= gib {
		return fmt.Sprintf("%.1f GiB", float64(n)/gib)
	}
	return fmt.Sprintf("%d MiB", n/mib)
}

// entry is one 16-byte partition table entry.
type entry struct {
	Boot  byte
	Type  byte
	Start uint32 // sectors
	Size  uint32 // sectors
}

func (e entry) bytes() []byte {
	b := make([]byte, 16)
	b[0] = e.Boot
	// CHS fields: the "use LBA" value every current tool writes for large disks.
	copy(b[1:4], []byte{0xfe, 0xff, 0xff})
	b[4] = e.Type
	copy(b[5:8], []byte{0xfe, 0xff, 0xff})
	binary.LittleEndian.PutUint32(b[8:], e.Start)
	binary.LittleEndian.PutUint32(b[12:], e.Size)
	return b
}

func parseEntry(b []byte) entry {
	return entry{Boot: b[0], Type: b[4], Start: binary.LittleEndian.Uint32(b[8:]), Size: binary.LittleEndian.Uint32(b[12:])}
}

func (e entry) empty() bool { return e.Type == typeEmpty && e.Start == 0 && e.Size == 0 }

const tableAt = 446 // the partition table in an MBR or EBR

// MBR reads the four primary entries of sector 0.
func readMBR(sec0 []byte) ([4]entry, error) {
	var t [4]entry
	if len(sec0) < sector || sec0[510] != 0x55 || sec0[511] != 0xaa {
		return t, errors.New("sector 0 has no MBR signature")
	}
	for i := range t {
		t[i] = parseEntry(sec0[tableAt+16*i:])
	}
	return t, nil
}

// Write is one sector to write: the byte offset on the disk and its 512 bytes.
type Write struct {
	At   int64
	Data []byte
}

// Sector0 returns sector 0 with slot 4 set to the extended partition and the rest as it was.
func (p Plan) Sector0(old []byte) []byte {
	s := append([]byte(nil), old[:sector]...)
	copy(s[tableAt+48:], entry{Type: typeExtended, Start: uint32(p.ExtStart / sector), Size: uint32(p.ExtSize / sector)}.bytes())
	return s
}

// EBRs returns the extended boot records: one before each logical partition. In each, the
// first entry is the partition (relative to the EBR), the second the next EBR (relative to
// the start of the extended partition).
func (p Plan) EBRs() []Write {
	var w []Write
	for i, x := range p.Parts {
		s := make([]byte, sector)
		copy(s[tableAt:], entry{Type: x.Type, Start: uint32((x.Start - x.EBR) / sector), Size: uint32(x.Size / sector)}.bytes())
		if i+1 < len(p.Parts) {
			n := p.Parts[i+1]
			copy(s[tableAt+16:], entry{Type: typeExtChain, Start: uint32((n.EBR - p.ExtStart) / sector), Size: uint32((n.Start + n.Size - n.EBR) / sector)}.bytes())
		}
		s[510], s[511] = 0x55, 0xaa
		w = append(w, Write{At: x.EBR, Data: s})
	}
	return w
}

// Stick is what CheckStick found on a disk.
type Stick struct {
	Table    [4]entry
	Shuffled []byte // if not nil: Windows moved the image's slots up; sector 0 put right
	Laid     []Part // logical partitions, if slot 4 holds an extended partition
	Orphan   []Part // logical partitions found at ImageZone while slot 4 is empty
	OrphanSz int64  // the extended partition they need
}

// CheckStick reads a disk and makes sure it is a pocketagent stick: an ISO 9660 image
// called POCKETAGENT at the start, the FAT32 POCKETAGENT partition in slot 3 inside the
// image zone, and nothing of the image beyond it.
func CheckStick(r io.ReaderAt) (Stick, error) {
	var st Stick
	sec0 := make([]byte, sector)
	if _, err := r.ReadAt(sec0, 0); err != nil {
		return st, fmt.Errorf("cannot read sector 0: %w", err)
	}
	t, err := readMBR(sec0)
	if err != nil {
		return st, err
	}
	if fixed := UnshuffleSlots(sec0); fixed != nil {
		st.Shuffled = fixed
		t, _ = readMBR(fixed)
	}
	st.Table = t
	pvd := make([]byte, 72)
	if _, err := r.ReadAt(pvd, 16*2048); err != nil || !bytes.Equal(pvd[1:6], []byte("CD001")) {
		return st, errors.New("this disk does not start with an ISO 9660 image: not a pocketagent stick")
	}
	if vol := strings.TrimRight(string(pvd[40:72]), " \x00"); vol != "POCKETAGENT" {
		return st, fmt.Errorf("the image on this disk is %q, not POCKETAGENT", vol)
	}
	s3 := t[2]
	if s3.Type != typeFAT32 {
		return st, errors.New("MBR slot 3 is not the FAT32 POCKETAGENT partition")
	}
	if int64(s3.Start+s3.Size)*sector > ImageZone {
		return st, fmt.Errorf("the POCKETAGENT partition ends beyond %s; this layout cannot be used", human(ImageZone))
	}
	bs := make([]byte, sector)
	if _, err := r.ReadAt(bs, int64(s3.Start)*sector); err != nil {
		return st, fmt.Errorf("cannot read the POCKETAGENT partition: %w", err)
	}
	if strings.TrimRight(string(bs[0x47:0x47+11]), " ") != "POCKETAGENT" {
		return st, errors.New("MBR slot 3 is not labelled POCKETAGENT")
	}
	for i := 0; i < 2; i++ {
		if int64(t[i].Start+t[i].Size)*sector > ImageZone {
			return st, fmt.Errorf("MBR slot %d ends beyond %s; this layout cannot be used", i+1, human(ImageZone))
		}
	}
	s4 := t[3]
	switch {
	case s4.empty():
		parts, size, err := readChain(r, ImageZone)
		if err == nil && len(parts) > 0 {
			st.Orphan, st.OrphanSz = parts, size
		}
	case s4.Type == typeExtended || s4.Type == typeExtChain:
		if int64(s4.Start)*sector != ImageZone {
			return st, fmt.Errorf("MBR slot 4 holds an extended partition at %s, not at %s", human(int64(s4.Start)*sector), human(ImageZone))
		}
		parts, _, err := readChain(r, ImageZone)
		if err != nil {
			return st, err
		}
		st.Laid = parts
	default:
		return st, fmt.Errorf("MBR slot 4 is in use (type 0x%02x): not touching it", s4.Type)
	}
	return st, nil
}

// readChain follows the EBRs of an extended partition at ext and returns its logical
// partitions and the size of the extended partition they fill. Labels are read from FAT32
// boot sectors; exFAT partitions are named by their type.
func readChain(r io.ReaderAt, ext int64) ([]Part, int64, error) {
	var parts []Part
	at := ext
	var end int64
	for i := 0; i < 64; i++ {
		s := make([]byte, sector)
		if _, err := r.ReadAt(s, at); err != nil {
			return nil, 0, fmt.Errorf("cannot read the extended boot record at %s: %w", human(at), err)
		}
		if s[510] != 0x55 || s[511] != 0xaa {
			return nil, 0, fmt.Errorf("no extended boot record at %s", human(at))
		}
		e, next := parseEntry(s[tableAt:]), parseEntry(s[tableAt+16:])
		if e.Type == typeEmpty || e.Size == 0 {
			return nil, 0, fmt.Errorf("an empty extended boot record at %s", human(at))
		}
		x := Part{Type: e.Type, EBR: at, Start: at + int64(e.Start)*sector, Size: int64(e.Size) * sector}
		x.FS, x.Label = fsOf(r, x)
		parts = append(parts, x)
		if x.Start+x.Size > end {
			end = x.Start + x.Size
		}
		if next.empty() {
			return parts, end - ext, nil
		}
		if next.Type != typeExtChain && next.Type != typeExtended {
			return nil, 0, fmt.Errorf("the extended boot record at %s links to type 0x%02x", human(at), next.Type)
		}
		nat := ext + int64(next.Start)*sector
		if nat <= at {
			return nil, 0, errors.New("the chain of extended boot records runs backwards")
		}
		at = nat
	}
	return nil, 0, errors.New("more than 64 logical partitions: not a pocketagent layout")
}

func fsOf(r io.ReaderAt, x Part) (fs, label string) {
	bs := make([]byte, sector)
	if _, err := r.ReadAt(bs, x.Start); err != nil {
		return "?", ""
	}
	switch {
	case bytes.Equal(bs[3:11], []byte("EXFAT   ")):
		return "exfat", "(exFAT)"
	case bytes.Equal(bs[0x52:0x5a], []byte("FAT32   ")):
		return "fat32", strings.TrimRight(string(bs[0x47:0x47+11]), " ")
	case bytes.Equal(bs[3:11], []byte("NTFS    ")):
		return "ntfs", "(NTFS)"
	}
	return "?", "(not formatted)"
}

// RestoreEntry is slot 4 as it has to be to bring back logical partitions found at
// ImageZone after an image update.
func (st Stick) RestoreEntry() entry {
	return entry{Type: typeExtended, Start: uint32(ImageZone / sector), Size: uint32(st.OrphanSz / sector)}
}

// SetSlot4 returns sector 0 with slot 4 replaced by e.
func SetSlot4(old []byte, e entry) []byte {
	s := append([]byte(nil), old[:sector]...)
	copy(s[tableAt+48:], e.bytes())
	return s
}

// SameImageSlots reports whether slots 1 to 3, and the boot code before them, are byte
// for byte the same in two copies of sector 0.
func SameImageSlots(a, b []byte) bool {
	return bytes.Equal(a[:tableAt+48], b[:tableAt+48]) && bytes.Equal(a[510:512], b[510:512])
}

// DiskpartScript is the Windows route: diskpart makes the extended partition, the
// logical partitions and their file systems, in the order of the plan.
func (p Plan) DiskpartScript(disk int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "select disk %d\n", disk)
	fmt.Fprintf(&b, "create partition extended offset=%d\n", p.ExtStart/1024)
	for i, x := range p.Parts {
		if i == len(p.Parts)-1 {
			b.WriteString("create partition logical\n")
		} else {
			fmt.Fprintf(&b, "create partition logical size=%d\n", x.Size/mib)
		}
		fmt.Fprintf(&b, "format fs=%s quick label=%s\n", x.FS, x.Label)
		b.WriteString("assign\n")
	}
	return b.String()
}

// Windows' diskpart writes the whole partition table again when it adds a partition, and
// it leaves out entries of type 0x00. Slot 1 of a hybrid ISO is such an entry (the ISO
// itself), so after `create partition extended` the EFI partition sits in slot 1,
// POCKETAGENT in slot 2 and the extended partition in slot 3. The stick still boots, but
// Linux no longer has a partition 1 with the ISO: live-boot mounts the whole disk, and
// then the kernel opens none of its partitions (no vault, no installers, no models).

// isoEntry is slot 1 of a pocketagent image: the ISO from isoOffset up to the POCKETAGENT
// partition, active. scripts/check-iso.sh checks every built image against this.
func isoEntry(pocketagentStart uint32) entry {
	return entry{Boot: 0x80, Type: typeEmpty, Start: isoOffset, Size: pocketagentStart - isoOffset}
}

// UnshuffleSlots returns sector 0 with the image's slots back in their places (1: the ISO,
// 2: its EFI partition, 3: POCKETAGENT, 4: the extended partition) when diskpart moved them
// up, and nil for any other table. Only the 64 bytes of the table change.
func UnshuffleSlots(sec0 []byte) []byte {
	t, err := readMBR(sec0)
	if err != nil {
		return nil
	}
	var esp, pa, ext *entry
	for i := range t {
		e := &t[i]
		switch {
		case e.empty():
		case e.Type == typeEFI && esp == nil:
			esp = e
		case e.Type == typeFAT32 && pa == nil:
			pa = e
		case (e.Type == typeExtended || e.Type == typeExtChain) && ext == nil && int64(e.Start)*sector == ImageZone:
			ext = e
		default:
			return nil // the ISO's own entry is still there, or something unknown
		}
	}
	if esp == nil || pa == nil || ext == nil || pa.Start <= isoOffset || esp.Start >= pa.Start {
		return nil
	}
	s := append([]byte(nil), sec0[:sector]...)
	slots := []entry{
		isoEntry(pa.Start),
		{Type: typeEFI, Start: esp.Start, Size: esp.Size},
		{Type: typeFAT32, Start: pa.Start, Size: pa.Size},
		{Type: typeExtended, Start: ext.Start, Size: ext.Size},
	}
	for i, e := range slots {
		copy(s[tableAt+16*i:], e.bytes())
	}
	return s
}

// ExtendedAt returns the entry of the extended partition at ImageZone, in whichever slot
// it is.
func ExtendedAt(sec0 []byte) (entry, bool) {
	t, err := readMBR(sec0)
	if err != nil {
		return entry{}, false
	}
	for _, e := range t {
		if (e.Type == typeExtended || e.Type == typeExtChain) && int64(e.Start)*sector == ImageZone {
			return entry{Type: typeExtended, Start: e.Start, Size: e.Size}, true
		}
	}
	return entry{}, false
}
