package scalebackend

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
	yowstore "github.com/trueforge-org/dexafix/pkg/withings/store"
)

func TestValidSetupRange(t *testing.T) {
	for _, c := range []struct {
		v    devicemodel.SetupSettings
		want bool
	}{
		{devicemodel.SetupSettings{IMT: 1, F: 0, G: 98067}, true},
		{devicemodel.SetupSettings{IMT: 0, F: 2147483647, G: 97600}, true},
		{devicemodel.SetupSettings{IMT: 1, F: 0, G: 98400}, true},
		{devicemodel.SetupSettings{IMT: -1, F: 0, G: 98067}, false},
		{devicemodel.SetupSettings{IMT: 2, F: 0, G: 98067}, false},
		{devicemodel.SetupSettings{IMT: 1, F: -1, G: 98067}, false},
		{devicemodel.SetupSettings{IMT: 1, F: 2147483648, G: 98067}, false},
		{devicemodel.SetupSettings{IMT: 1, F: 0, G: 97599}, false},
		{devicemodel.SetupSettings{IMT: 1, F: 0, G: 98401}, false},
	} {
		if got := ValidSetup(c.v); got != c.want {
			t.Errorf("%+v: got %v, want %v", c.v, got, c.want)
		}
	}
}

func TestEffectiveSetupPrecedenceAndIncompleteCapture(t *testing.T) {
	wbs05 := model("WBS05")
	captured := `{"ind":{"IMT":0,"F":2,"G":98100},"roster":[{"id":1}]}`
	incomplete := `{"ind":{"IMT":1,"F":0},"roster":[{"id":1}]}`
	for _, c := range []struct {
		name   string
		m      devicemodel.Model
		sc     yowstore.Scale
		want   *devicemodel.SetupSettings
		source string
	}{
		{"model without settings", model("WBS13"),
			yowstore.Scale{Captured: captured, SetupSettings: `{"IMT":0,"F":1,"G":98000}`}, nil, ""},
		{"model default without a capture", wbs05,
			yowstore.Scale{}, &devicemodel.SetupSettings{IMT: 1, F: 0, G: 98067}, "Model default"},
		{"captured values", wbs05,
			yowstore.Scale{Captured: captured}, &devicemodel.SetupSettings{IMT: 0, F: 2, G: 98100}, "Captured from Withings"},
		{"capture lacks a value", wbs05,
			yowstore.Scale{Captured: incomplete}, nil, "Capture incomplete; no setup values are sent"},
		{"capture without ind", wbs05,
			yowstore.Scale{Captured: `{"roster":[{"id":1}]}`}, nil, "Capture incomplete; no setup values are sent"},
		{"override wins over capture", wbs05,
			yowstore.Scale{Captured: captured, SetupSettings: `{"IMT":1,"F":5,"G":97900}`},
			&devicemodel.SetupSettings{IMT: 1, F: 5, G: 97900}, "Set here"},
		{"override wins over an incomplete capture", wbs05,
			yowstore.Scale{Captured: incomplete, SetupSettings: `{"IMT":1,"F":5,"G":97900}`},
			&devicemodel.SetupSettings{IMT: 1, F: 5, G: 97900}, "Set here"},
		{"invalid override falls back to the capture", wbs05,
			yowstore.Scale{Captured: captured, SetupSettings: `{"IMT":2,"F":0,"G":98067}`},
			&devicemodel.SetupSettings{IMT: 0, F: 2, G: 98100}, "Captured from Withings"},
		{"unreadable override falls back to the default", wbs05,
			yowstore.Scale{SetupSettings: "{not json"},
			&devicemodel.SetupSettings{IMT: 1, F: 0, G: 98067}, "Model default"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, source := EffectiveSetup(c.m, c.sc)
			if !reflect.DeepEqual(got, c.want) || source != c.source {
				t.Fatalf("got %+v %q, want %+v %q", got, source, c.want, c.source)
			}
		})
	}
}

func TestCapturedScreenBasesKeepNonLocalCapturedBases(t *testing.T) {
	capt := parseCaptured(`{"roster":[{"id":5,"cs":"11,1,6"},{"id":6,"cs":"12,3"},{"id":7,"cs":""}]}`)
	b := capturedScreenBases(model("WBS04"), capt)
	if b.first != "11,1,6" || b.forSlot(5) != "11,1,6" || b.forSlot(6) != "12,3" || b.forSlot(99) != "11,1,6" {
		t.Fatalf("%+v %+v", b, b.byID)
	}
	// A local roster builds its own base, and a model without screens has none.
	if got := capturedScreenBases(model("WBS13"), capt); got.first != "2" || len(got.byID) != 0 {
		t.Fatalf("local roster: %+v", got)
	}
	if got := capturedScreenBases(model("WBS06"), capt); got.first != "2" || len(got.byID) != 0 {
		t.Fatalf("no screens: %+v", got)
	}
	for _, raw := range []string{`{"roster":"not a list"}`, `{"roster":[{"id":1,"cs":"x"}]}`, `{}`} {
		if got := capturedScreenBases(model("WBS04"), parseCaptured(raw)); got.first != "2" || len(got.byID) != 0 {
			t.Errorf("%s: %+v", raw, got)
		}
	}
	// A person listed without a usable list is skipped, and the first base stays "2".
	skipped := capturedScreenBases(model("WBS04"), parseCaptured(`{"roster":[{"id":5,"cs":""},{"id":6,"cs":"12,3"}]}`))
	if skipped.first != "2" || skipped.forSlot(6) != "12,3" || skipped.forSlot(5) != "2" {
		t.Fatalf("skipped: %+v", skipped)
	}
}

func TestCheckSlotsWithCaptureUsesTheCapturedBase(t *testing.T) {
	const capture = `{"roster":[{"id":5,"cs":"11,1,6"},{"id":6,"cs":"12,3"}]}`
	got, err := CheckSlotsWithCapture(model("WBS04"), 7, []SlotInput{{YOWUserID: 5, UserID: 1, ShortName: "A", Screens: "1,6"}}, capture)
	if err != nil || got[0].Screens != "11,1,6" {
		t.Fatalf("first captured base: %+v %v", got, err)
	}
	// The person's own captured base wins over the first one.
	got, err = CheckSlotsWithCapture(model("WBS04"), 7, []SlotInput{{YOWUserID: 6, UserID: 1, ShortName: "A", Screens: "3"}}, capture)
	if err != nil || got[0].Screens != "12,3" {
		t.Fatalf("own captured base: %+v %v", got, err)
	}
	// A person not in the capture gets the first captured base.
	got, err = CheckSlotsWithCapture(model("WBS04"), 7, []SlotInput{{YOWUserID: 9, UserID: 1, ShortName: "A", Screens: "3"}}, capture)
	if err != nil || got[0].Screens != "11,3" {
		t.Fatalf("other base: %+v %v", got, err)
	}
	// The old fixed-2 choice is accepted and moved onto the captured first screen.
	got, err = CheckSlotsWithCapture(model("WBS04"), 7, []SlotInput{{YOWUserID: 5, UserID: 1, ShortName: "A", Screens: "2,1,3"}}, capture)
	if err != nil || got[0].Screens != "11,2,1,3" {
		t.Fatalf("old fixed-2 list: %+v %v", got, err)
	}
	got, err = CheckSlotsWithCapture(model("WBS04"), 7, []SlotInput{{YOWUserID: 9, UserID: 1, ShortName: "A", Screens: "2"}}, capture)
	if err != nil || got[0].Screens != "11,2" {
		t.Fatalf("old fixed-2 marker: %+v %v", got, err)
	}
	// A local roster keeps its own base, and CheckSlots accepts its choices.
	got, err = CheckSlotsWithCapture(model("WBS13"), 7, []SlotInput{{YOWUserID: 5, UserID: 1, ShortName: "A", Screens: "6,1"}}, capture)
	if err != nil || got[0].Screens != "2,6,1" {
		t.Fatalf("local roster: %+v %v", got, err)
	}
	if got, err := CheckSlots(model("WBS13"), 7, []SlotInput{{UserID: 1, ShortName: "A", Screens: "6,1"}}); err != nil || got[0].Screens != "2,6,1" {
		t.Fatalf("plain CheckSlots: %+v %v", got, err)
	}
	// Still refused when a screen is not offered.
	if _, err := CheckSlotsWithCapture(model("WBS04"), 7, []SlotInput{{YOWUserID: 5, UserID: 1, ShortName: "A", Screens: "2,99"}}, capture); err == nil || !strings.Contains(err.Error(), "does not offer") {
		t.Fatalf("unoffered screen: %v", err)
	}
	// An unreadable capture is no capture.
	got, err = CheckSlotsWithCapture(model("WBS04"), 7, []SlotInput{{YOWUserID: 5, UserID: 1, ShortName: "A", Screens: "2,1"}}, "{not json")
	if err != nil || got[0].Screens != "2,1" {
		t.Fatalf("no capture: %+v %v", got, err)
	}
}

func TestSlotConfigurationsPreviewsChoicesAndLocks(t *testing.T) {
	t.Run("eligible local roster", func(t *testing.T) {
		r := newRig(t)
		r.st.slots[0].Screens = "6,1"
		first, people, err := r.svc.SlotConfigurations(t.Context(), r.st.scales[macKey], model("WBS13"))
		if err != nil {
			t.Fatal(err)
		}
		if first.Fixed != 2 || !slices.Equal(first.Shown, []int{1, 3}) {
			t.Fatalf("new choice: %+v", first)
		}
		p := people[100]
		if p.Locked || p.Choice == nil || p.Choice.Fixed != 2 || !slices.Equal(p.Choice.Shown, []int{6, 1}) ||
			!slices.Equal(p.Screens, []int{2, 6, 1}) || p.Stored != "6,1" {
			t.Fatalf("person: %+v choice %+v", p, p.Choice)
		}
	})
	t.Run("ineligible local roster is locked", func(t *testing.T) {
		r := newRig(t)
		r.st.slots[0].Screens = "6,1"
		r.mem.members[0].Birth = "2012-01-01"
		_, people, err := r.svc.SlotConfigurations(t.Context(), r.st.scales[macKey], model("WBS13"))
		if err != nil {
			t.Fatal(err)
		}
		p := people[100]
		if !p.Locked || p.Choice == nil || p.Choice.Fixed != 2 || len(p.Choice.Shown) != 0 ||
			!slices.Equal(p.Screens, []int{2}) || p.Stored != "6,1" {
			t.Fatalf("person: %+v choice %+v", p, p.Choice)
		}
	})
	t.Run("non-local captured base and body type", func(t *testing.T) {
		r := newRig(t)
		r.scaleOf("WBS04", `{"roster":[{"id":5,"sn":"CAP","fn":"Cap","cs":"11,1,6","fm":131,"ht":1.7,"agt":30,"wt":70,"cr":1,"sx":0}]}`)
		r.st.slots[0] = yowstore.Slot{DeviceID: 7, YOWUserID: 5, UserID: 100, ShortName: "ALX", Screens: "1,6", Reference: Reference(80, 0)}
		first, people, err := r.svc.SlotConfigurations(t.Context(), r.st.scales[macKey], model("WBS04"))
		if err != nil {
			t.Fatal(err)
		}
		if first.Fixed != 11 || !slices.Equal(first.Shown, []int{1, 6}) {
			t.Fatalf("new choice: %+v", first)
		}
		p := people[100]
		if p.Locked || p.Choice == nil || p.Choice.Fixed != 11 || !slices.Equal(p.Choice.Shown, []int{1, 6}) ||
			!slices.Equal(p.Screens, []int{11, 1, 6}) || p.BodyType != "standard" {
			t.Fatalf("person: %+v choice %+v", p, p.Choice)
		}
	})
	t.Run("features for a body scan", func(t *testing.T) {
		r := newRig(t)
		r.scaleOf("WBS08", "")
		r.st.slots[0].Screens = "2,1,20"
		r.st.slots[0].Pacemaker = true
		r.st.slots[0].BodyType = "athlete"
		_, people, err := r.svc.SlotConfigurations(t.Context(), r.st.scales[macKey], model("WBS08"))
		if err != nil {
			t.Fatal(err)
		}
		p := people[100]
		if !p.Pacemaker || p.BodyType != "athlete" || !slices.Equal(p.Features, []int{4, 50, 67}) ||
			!slices.Equal(p.Screens, []int{2, 1, 20}) {
			t.Fatalf("person: %+v choice %+v", p, p.Choice)
		}
	})
	t.Run("store error", func(t *testing.T) {
		r := newRig(t)
		r.faults.set("ListSlots")
		if _, _, err := r.svc.SlotConfigurations(t.Context(), r.st.scales[macKey], model("WBS13")); err == nil {
			t.Fatal("error expected")
		}
	})
}
