//go:build !linux && !windows

package main

import "errors"

const adminHint = ""

var errNoLayoutHere = errors.New("dividing the free space is not possible from macOS (diskutil cannot make logical partitions): boot the stick and pick \"Prepare the free space\" in its menu")

func findDisk(string) (disk, error)        { return disk{}, errNoLayoutHere }
func applyLayout(disk, Plan, []byte) error { return errNoLayoutHere }
func restoreLayout(disk, []byte) error     { return errNoLayoutHere }

func clearLayout(disk, []byte, []Part) error { return errNoLayoutHere }
