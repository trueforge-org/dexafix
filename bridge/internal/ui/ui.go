// Package ui is the bridge's window, drawn with Gio. It only draws what internal/app says and passes
// on what a person presses: there is no logic here. Every text is drawn as plain text.
package ui

import (
	"image/color"
	"io"
	"log"
	"os"
	"strings"
	"unicode/utf8"

	gioapp "gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/trueforge-org/dexafix/bridge/internal/app"
)

type (
	c = layout.Context
	d = layout.Dimensions
)

var (
	warning = color.NRGBA{R: 0xa8, G: 0x1c, B: 0x1c, A: 0xff}
	muted   = color.NRGBA{R: 0x60, G: 0x60, B: 0x60, A: 0xff}
)

type window struct {
	app     *app.App
	version string
	theme   *material.Theme

	invitation                        widget.Editor
	paste, connect, forget, reconnect widget.Clickable
	copyLog                           widget.Clickable
	logText                           widget.Editor
	notice                            widget.Selectable
}

// Run shows the window and ends the process when it is closed. changed receives a value when the
// app has news. It must be called on the main goroutine and does not return.
func Run(a *app.App, version string, changed <-chan struct{}) {
	w := new(gioapp.Window)
	w.Option(gioapp.Title("DexaFix bridge"), gioapp.Size(unit.Dp(560), unit.Dp(640)), gioapp.MinSize(unit.Dp(360), unit.Dp(400)))
	guarded := guardQuit()
	go func() {
		for range changed {
			// The system's own "Quit" must be refused during a firmware update too.
			if guarded {
				setBusy(a.View().Flashing)
			}
			w.Invalidate()
		}
	}()
	go func() {
		err := loop(w, a, version)
		a.Shutdown() // waits for a firmware update
		if err != nil {
			log.Print("The window could not be shown: ", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	gioapp.Main()
}

func loop(w *gioapp.Window, a *app.App, version string) error {
	ui := &window{app: a, version: version, theme: material.NewTheme()}
	ui.theme.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	ui.invitation = widget.Editor{SingleLine: true, Submit: true, Mask: '•', MaxLen: 4096}
	ui.logText = widget.Editor{ReadOnly: true}
	var ops op.Ops
	for {
		event := w.Event()
		guardView(w, event)
		switch e := event.(type) {
		case gioapp.DestroyEvent:
			return e.Err
		case *gioapp.ClosingEvent:
			if !a.Close() {
				e.Abort()
				w.Invalidate()
			}
		case gioapp.FrameEvent:
			gtx := gioapp.NewContext(&ops, e)
			ui.layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

func (ui *window) layout(gtx c) d {
	v := ui.app.View()
	ui.events(gtx, v)
	ui.showLog(strings.Join(v.Log, "\n"))
	return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx c) d {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(material.H5(ui.theme, "DexaFix bridge").Layout),
			layout.Rigid(ui.note("Version "+ui.version)),
			layout.Rigid(ui.space(12)),
			layout.Rigid(func(gtx c) d {
				if v.Notice == "" {
					return d{}
				}
				label := material.Body1(ui.theme, v.Notice)
				label.Color = warning
				label.State = &ui.notice
				return layout.Inset{Bottom: unit.Dp(12)}.Layout(gtx, label.Layout)
			}),
			layout.Rigid(func(gtx c) d {
				switch v.Phase {
				case app.PhaseInvite:
					return ui.invite(gtx)
				case app.PhasePairing:
					return material.Body1(ui.theme, "Pairing…").Layout(gtx)
				}
				return ui.paired(gtx, v)
			}),
			layout.Rigid(ui.space(12)),
			layout.Rigid(ui.note("Log")),
			layout.Rigid(ui.space(4)),
			layout.Flexed(1, func(gtx c) d {
				gtx.Constraints.Min = gtx.Constraints.Max
				editor := material.Editor(ui.theme, &ui.logText, "")
				editor.TextSize = unit.Sp(12)
				return editor.Layout(gtx)
			}),
			layout.Rigid(ui.space(8)),
			layout.Rigid(ui.buttons(button{&ui.copyLog, "Copy log"})),
		)
	})
}

// showLog puts the log into its box, which can be selected and copied from, and follows its end.
// While something is selected the text stays as it is, so that new lines do not undo the selection.
func (ui *window) showLog(s string) {
	if s == ui.logText.Text() || ui.logText.SelectionLen() != 0 {
		return
	}
	ui.logText.SetText(s)
	end := utf8.RuneCountInString(s)
	ui.logText.SetCaret(end, end)
}

// events acts on what was pressed since the last frame. What waits for the bridge runs aside, so
// that the window stays alive.
func (ui *window) events(gtx c, v app.View) {
	if ui.paste.Clicked(gtx) {
		ui.invitation.SetText("")
		gtx.Execute(clipboard.ReadCmd{Tag: &ui.invitation})
	}
	if ui.copyLog.Clicked(gtx) {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(strings.Join(v.Log, "\n")))})
	}
	// The log takes no input; this reads away what its editor reports.
	for {
		if _, ok := ui.logText.Update(gtx); !ok {
			break
		}
	}
	submit := ui.connect.Clicked(gtx)
	for {
		e, ok := ui.invitation.Update(gtx)
		if !ok {
			break
		}
		if _, ok := e.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	if submit && v.Phase == app.PhaseInvite && ui.invitation.Text() != "" {
		ui.app.Pair(ui.invitation.Text())
		ui.invitation.SetText("") // the invitation is a secret: it is not kept on the screen
	}
	if ui.forget.Clicked(gtx) {
		go ui.app.Forget()
	}
	if ui.reconnect.Clicked(gtx) {
		go ui.app.Reconnect()
	}
}

func (ui *window) invite(gtx c) d {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(material.Body1(ui.theme, "Set up your scale in DexaFix, choose the DexaFix bridge and copy the invitation. Paste it here.").Layout),
		layout.Rigid(ui.space(8)),
		layout.Rigid(func(gtx c) d {
			return widget.Border{Color: muted, Width: unit.Dp(1), CornerRadius: unit.Dp(4)}.Layout(gtx, func(gtx c) d {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.UniformInset(unit.Dp(8)).Layout(gtx, material.Editor(ui.theme, &ui.invitation, "Invitation").Layout)
			})
		}),
		layout.Rigid(ui.space(8)),
		layout.Rigid(ui.buttons(button{&ui.paste, "Paste"}, button{&ui.connect, "Connect"})),
	)
}

func (ui *window) paired(gtx c, v app.View) d {
	children := []layout.FlexChild{
		layout.Rigid(ui.field("Server", v.Server)),
		layout.Rigid(ui.field("Connection", v.Connection)),
		layout.Rigid(ui.field("Scale", v.Scale)),
	}
	if v.Operation != "" {
		children = append(children, layout.Rigid(ui.field("Activity", v.Operation)))
	}
	if v.Progress >= 0 {
		children = append(children, layout.Rigid(ui.space(4)), layout.Rigid(material.ProgressBar(ui.theme, v.Progress).Layout))
	}
	if v.Flashing {
		label := material.Body1(ui.theme, "Updating the firmware. Keep this window open, do not close the lid or shut down, and keep the scale close by.")
		label.Color = warning
		children = append(children, layout.Rigid(ui.space(8)), layout.Rigid(label.Layout))
	}
	pressable := []button{{&ui.forget, "Forget pairing"}}
	if v.Stopped {
		pressable = append(pressable, button{&ui.reconnect, "Reconnect"})
	}
	children = append(children, layout.Rigid(ui.space(12)), layout.Rigid(ui.buttons(pressable...)))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

type button struct {
	click *widget.Clickable
	label string
}

func (ui *window) buttons(list ...button) layout.Widget {
	return func(gtx c) d {
		var children []layout.FlexChild
		for _, b := range list {
			children = append(children, layout.Rigid(material.Button(ui.theme, b.click, b.label).Layout),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout))
		}
		return layout.Flex{}.Layout(gtx, children...)
	}
}

func (ui *window) field(name, value string) layout.Widget {
	return func(gtx c) d {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(func(gtx c) d {
				gtx.Constraints.Min.X = gtx.Dp(unit.Dp(96))
				label := material.Body1(ui.theme, name)
				label.Color = muted
				return label.Layout(gtx)
			}),
			layout.Flexed(1, material.Body1(ui.theme, value).Layout),
		)
	}
}

func (ui *window) note(s string) layout.Widget {
	label := material.Caption(ui.theme, s)
	label.Color = muted
	return label.Layout
}

func (ui *window) space(dp float32) layout.Widget {
	return layout.Spacer{Height: unit.Dp(dp)}.Layout
}
