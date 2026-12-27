//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/sys/windows"
)

// windowsVolumes asks Windows for the drive letters of the stick's partitions. Windows
// gives every FAT32 and exFAT partition of a USB stick a letter by itself.
type windowsVolumes struct{ disk int }

func openVolumes(stick string) (volumes, error) {
	d, err := findDisk(stick)
	if err != nil {
		return nil, err
	}
	if !d.Removable {
		return nil, errors.New("the POCKETAGENT drive is not on a removable USB disk: not touching it")
	}
	return windowsVolumes{disk: d.Number}, nil
}

func (v windowsVolumes) Find(label string) (string, error) {
	ps := fmt.Sprintf(`$v = Get-Partition -DiskNumber %d | Get-Volume | Where-Object FileSystemLabel -eq $env:PA_LABEL | Select-Object -First 1; `+
		`if ($v) { "found|$($v.DriveLetter)" } else { "none|" }`, v.disk)
	out, err := powershell(ps, "PA_LABEL="+label)
	if err != nil {
		return "", fmt.Errorf("cannot ask Windows for %s: %w", label, err)
	}
	kind, letter, _ := strings.Cut(strings.TrimSpace(out), "|")
	switch {
	case kind == "none":
		return "", errNoVolume
	case len(letter) != 1:
		return "", fmt.Errorf("%s has no drive letter: give it one in Disk Management", label)
	}
	return letter + `:\`, nil
}

func (windowsVolumes) Close() {}

// mountISO opens the ISO as a drive (Windows does that without administrator rights).
func osMountISO(iso string) (string, func(), error) {
	out, err := powershell(`$v = Mount-DiskImage -ImagePath $env:PA_ISO -PassThru | Get-Volume; $v.DriveLetter`, "PA_ISO="+iso)
	letter := strings.TrimSpace(out)
	if err != nil || len(letter) != 1 {
		return "", nil, fmt.Errorf("Windows could not open %s as a drive: %v %s", iso, err, out)
	}
	return letter + `:\`, func() { _, _ = powershell(`Dismount-DiskImage -ImagePath $env:PA_ISO | Out-Null`, "PA_ISO="+iso) }, nil
}

// splitWIM runs Microsoft's DISM, which needs administrator rights: Windows asks (UAC).
func splitWIM(src, dst string) error {
	fmt.Println("Windows asks for administrator rights for DISM, Microsoft's own tool for this.")
	ps := `$a = @('/Split-Image', ('/ImageFile:"' + $env:PA_SRC + '"'), ('/SWMFile:"' + $env:PA_DST + '"'), '/FileSize:` +
		fmt.Sprint(wimPart) + `'); ` +
		`$p = Start-Process -FilePath dism.exe -ArgumentList $a -Verb RunAs -Wait -PassThru; exit $p.ExitCode`
	if out, err := powershell(ps, "PA_SRC="+src, "PA_DST="+dst); err != nil {
		return fmt.Errorf("DISM could not split install.wim: %v %s", err, out)
	}
	return nil
}

func powershell(script string, env ...string) (string, error) {
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	c.Env = append(os.Environ(), env...)
	out, err := c.Output()
	return string(out), err
}

// isAdmin: this program runs with administrator rights (elevated), which layout needs.
func isAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

const adminSteps = `  1. Close this window.
  2. Right-click pocketagent-setup-windows-amd64.exe on the POCKETAGENT drive (in its
     setup folder) and choose "Run as administrator"; Windows asks for permission.
  3. Choose the installers again: the slots are made first.`

// osVolumeSize is the size of the volume at dir (a drive's root, such as F:\).
func osVolumeSize(dir string) (int64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, err
	}
	return int64(total), nil
}
