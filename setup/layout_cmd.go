// pocketagent-setup layout: divide the free space of the stick (decision 0003).
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

var linuxFlag = flag.Int("linux", DefaultLinuxSlots, "")

// disk is the physical disk under the stick's POCKETAGENT drive, as the operating system
// reports it.
type disk struct {
	Path      string // /dev/sdb, or \\.\PhysicalDrive2
	Name      string // what the person types to confirm: sdb, or PhysicalDrive2
	Model     string
	Size      int64
	Removable bool // a USB disk that is not the system disk
	Number    int  // Windows' disk number
}

func (d disk) String() string {
	return fmt.Sprintf("%s: %s, %s", d.Name, strings.TrimSpace(d.Model), human(d.Size))
}

// alignedReader reads whole sectors only: Windows refuses anything else on a raw disk.
type alignedReader struct{ r io.ReaderAt }

func (a alignedReader) ReadAt(p []byte, off int64) (int, error) {
	start := off / sector * sector
	end := (off + int64(len(p)) + sector - 1) / sector * sector
	buf := make([]byte, end-start)
	n, err := a.r.ReadAt(buf, start)
	if int64(n) < off-start+int64(len(p)) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return 0, err
	}
	return copy(p, buf[off-start:]), nil
}

func readSector0(path string) ([]byte, Stick, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Stick{}, fmt.Errorf("cannot read %s: %w%s", path, err, adminHint)
	}
	defer f.Close()
	r := alignedReader{f}
	s := make([]byte, sector)
	if _, err := r.ReadAt(s, 0); err != nil {
		return nil, Stick{}, err
	}
	st, err := CheckStick(r)
	return s, st, err
}

func cmdLayout(stick string, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	if sub != "" && sub != "plan" && sub != "redo" {
		return errors.New("usage: pocketagent-setup layout [plan|redo] [--linux=N]")
	}
	d, err := findDisk(stick)
	if err != nil {
		return err
	}
	fmt.Printf("The stick: %s\n\n", d)
	if !d.Removable {
		return errors.New("this disk is not a removable USB disk, or it is the system disk: not touching it")
	}
	sec0, st, err := readSector0(d.Path)
	if err != nil {
		return err
	}

	switch {
	case st.Shuffled != nil:
		fmt.Println("Windows rearranged this stick's partition table when the free space was divided:")
		fmt.Println("the image's own entry is gone, so on the stick the vault, the installers and")
		fmt.Println("the models cannot be opened. This puts the entries back in their places.")
		fmt.Println("Only the partition table changes; nothing is formatted or erased.")
		if sub == "plan" {
			return nil
		}
		fmt.Println()
		if err := confirmDisk(d); err != nil {
			return err
		}
		return checked(d, stick, st.Shuffled, func() error { return restoreLayout(d, st.Shuffled) })
	case len(st.Laid) > 0:
		fmt.Println("The free space is already divided:")
		printParts(st.Laid)
		small, isSmall := SmallWindowsSlot(st.Laid)
		if !isSmall && sub != "redo" {
			return nil
		}
		if isSmall {
			fmt.Printf("\nPA-WINDOWS is %s: Windows 11 no longer fits in it (its ISO is about 9 GB).\n"+
				"The layout can be made again, with a PA-WINDOWS of %s.\n", human(small.Size), human(WindowsSlotSize))
		}
		return redoLayout(d, stick, sub, sec0, st.Laid)
	case len(st.Orphan) > 0 && sub == "redo":
		return redoLayout(d, stick, sub, sec0, st.Orphan)
	case len(st.Orphan) > 0:
		fmt.Println("The partitions after the image are still there, but the partition table no")
		fmt.Println("longer lists them (the image was written again). Found:")
		printParts(st.Orphan)
		if sub == "plan" {
			return nil
		}
		fmt.Println("\nThis puts them back in the table. Nothing is formatted or erased.")
		if err := confirmDisk(d); err != nil {
			return err
		}
		return checked(d, stick, sec0, func() error { return restoreLayout(d, SetSlot4(sec0, st.RestoreEntry())) })
	}

	p, err := NewPlan(d.Size, *linuxFlag)
	if err != nil {
		return err
	}
	fmt.Println("The new layout (decision 0003):")
	fmt.Print(p)
	if len(p.Parts)-2 < *linuxFlag {
		fmt.Printf("Only %d Linux slot(s) fit on this stick.\n", len(p.Parts)-2)
	}
	if sub == "plan" {
		return nil
	}
	fmt.Println("\nEverything after the first 8 GiB of the stick is erased. The image and the vault")
	fmt.Println("(the POCKETAGENT drive) stay as they are.")
	if err := confirmDisk(d); err != nil {
		return err
	}
	return checked(d, stick, sec0, func() error { return applyLayout(d, p, sec0) })
}

// redoLayout makes the layout again over an old one: everything after the image zone is
// erased, the image zone (the image and the vault) is not touched. The person confirms by
// typing the disk's name, and checked() makes sure the image's slots and the vault are as
// they were afterwards.
func redoLayout(d disk, stick, sub string, sec0 []byte, old []Part) error {
	p, err := NewPlan(d.Size, *linuxFlag)
	if err != nil {
		return err
	}
	fmt.Println("\nThe new layout (decision 0003):")
	fmt.Print(p)
	if sub == "plan" {
		return nil
	}
	fmt.Println("\nMaking the layout again ERASES everything after the first 8 GiB: every installer")
	fmt.Println("slot and PA-DATA, with the ISOs kept in PA-DATA/isos and a Windows answer file.")
	fmt.Println("Copy what you want to keep first. The image and the vault (the POCKETAGENT drive)")
	fmt.Println("stay as they are.")
	if err := confirmDisk(d); err != nil {
		return err
	}
	return checked(d, stick, sec0, func() error {
		if err := clearLayout(d, sec0, old); err != nil {
			return err
		}
		return applyLayout(d, p, sec0)
	})
}

func printParts(ps []Part) {
	for _, x := range ps {
		fmt.Printf("  %-16s %-6s %10s\n", x.Label, x.FS, human(x.Size))
	}
}

// confirmDisk asks the person to type the disk's name, as pa-diskguard allow does. Without
// a terminal, so from an agent's tool call, it refuses.
func confirmDisk(d disk) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("changing the partitions needs a person at a terminal")
	}
	fmt.Printf("Type %s to go ahead, anything else stops: ", d.Name)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	if strings.TrimSpace(line) != d.Name {
		return errors.New("stopped; nothing was changed")
	}
	return nil
}

// checked runs a change to the disk and then checks that the image's slots and the vault
// are as they were. The vault is small, so a copy is kept in memory to put back.
func checked(d disk, stick string, sec0 []byte, change func() error) error {
	vault := filepath.Join(stick, "vault")
	before, err := readTree(vault)
	if err != nil {
		return fmt.Errorf("cannot read the vault before the change, so nothing was changed: %w", err)
	}
	if err := change(); err != nil {
		return err
	}
	after0, st, err := readSector0(d.Path)
	switch {
	case err != nil:
		return fmt.Errorf("the change ran, but the stick no longer checks out: %w", err)
	case !SameImageSlots(sec0, after0):
		return errors.New("the image's partition entries changed. Rewrite the image; the vault is on the POCKETAGENT drive")
	case len(st.Laid) == 0:
		return errors.New("the change ran, but no partitions were found after the image")
	}
	after, err := readTree(vault)
	if err != nil || !sameTree(before, after) {
		fmt.Println("The vault is not the same as before. Writing back the copy from memory...")
		if err := writeTree(vault, before); err != nil {
			return fmt.Errorf("could not write the vault back: %w", err)
		}
		fmt.Println("The vault is back as it was.")
	}
	fmt.Println("\nDone. The stick now has:")
	printParts(st.Laid)
	return nil
}

// readTree reads every file under dir; a missing dir is an empty tree.
func readTree(dir string) (map[string][]byte, error) {
	t := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && path == dir {
				return fs.SkipDir
			}
			return err
		}
		if e.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		t[rel] = b
		return nil
	})
	return t, err
}

func sameTree(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

func writeTree(dir string, t map[string][]byte) error {
	for rel, b := range t {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return err
		}
	}
	return nil
}
