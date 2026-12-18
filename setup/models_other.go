//go:build !windows

package main

// findData looks for PA-DATA where Linux desktops, macOS and the stick mount it.
func findData() string { return firstDir(dataCandidates()) }
