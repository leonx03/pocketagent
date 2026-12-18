//go:build windows

package main

import (
	"strings"

	"golang.org/x/sys/windows"
)

// findData looks for the drive labelled PA-DATA.
func findData() string {
	for l := 'D'; l <= 'Z'; l++ {
		root := string(l) + `:\`
		p, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		label := make([]uint16, windows.MAX_PATH+1)
		if windows.GetVolumeInformation(p, &label[0], uint32(len(label)), nil, nil, nil, nil, 0) != nil {
			continue
		}
		if strings.EqualFold(windows.UTF16ToString(label), dataLabel) {
			return root
		}
	}
	return ""
}
