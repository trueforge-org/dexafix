//go:build !windows && (!darwin || ios)

package ui

import (
	gioapp "gioui.org/app"
	"gioui.org/io/event"
)

// Only macOS and Windows end a program without its window's close button.
func guardQuit() bool { return false }

func guardView(*gioapp.Window, event.Event) {}

func setBusy(bool) {}
