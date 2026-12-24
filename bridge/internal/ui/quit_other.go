//go:build !darwin || ios

package ui

// Only macOS ends a program without asking its window.
func guardQuit() bool { return false }

func setBusy(bool) {}
