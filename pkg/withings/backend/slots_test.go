package scalebackend

import (
	"strings"
	"testing"
)

func TestSlotsAreCheckedAndNumbered(t *testing.T) {
	m := mustModel(t, "WBS04")
	out, err := CheckSlots(m, 7, []SlotInput{
		{YOWUserID: 2, UserID: 10, ShortName: " alx "},
		{UserID: 11, ShortName: "bo", Screens: "2, 3,12"},
		{UserID: 12, ShortName: "C3", Screens: "2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 || out[0].YOWUserID != 2 || out[0].ShortName != "ALX" || out[0].DeviceID != 7 ||
		out[1].YOWUserID != 1 || out[1].Screens != "2,3,12" || out[2].YOWUserID != 3 || out[2].Screens != "2" {
		t.Fatalf("%+v", out)
	}
	if out, err = CheckSlots(m, 7, nil); err != nil || len(out) != 0 {
		t.Fatal(out, err)
	}
}

func TestSlotsAreRefused(t *testing.T) {
	m := mustModel(t, "WBS04")
	nine := make([]SlotInput, 9)
	cases := []struct {
		name string
		m    string
		in   []SlotInput
		want string
	}{
		{"nine", "WBS04", nine, "at most 8"},
		{"negative id", "WBS04", []SlotInput{{YOWUserID: -1, UserID: 1, ShortName: "A"}}, "slot number"},
		{"huge id", "WBS04", []SlotInput{{YOWUserID: 1 << 40, UserID: 1, ShortName: "A"}}, "slot number"},
		{"same id", "WBS04", []SlotInput{{YOWUserID: 1, UserID: 1, ShortName: "A"}, {YOWUserID: 1, UserID: 2, ShortName: "B"}}, "same slot"},
		{"same user", "WBS04", []SlotInput{{UserID: 1, ShortName: "A"}, {UserID: 1, ShortName: "B"}}, "only one slot"},
		{"bad short", "WBS04", []SlotInput{{UserID: 1, ShortName: "ABCD"}}, "one to three"},
		{"empty short", "WBS04", []SlotInput{{UserID: 1}}, "one to three"},
		{"same short", "WBS04", []SlotInput{{UserID: 1, ShortName: "ab"}, {UserID: 2, ShortName: "AB"}}, "already used"},
		{"junk screens", "WBS04", []SlotInput{{UserID: 1, ShortName: "A", Screens: "x"}}, "list of numbers"},
		{"not offered", "WBS04", []SlotInput{{UserID: 1, ShortName: "A", Screens: "2,99"}}, "does not offer"},
		{"no choice", "WBS13", []SlotInput{{UserID: 1, ShortName: "A", Screens: "2,1"}}, "no choice of screens"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mm := m
			if c.m != "WBS04" {
				mm = mustModel(t, c.m)
			}
			_, err := CheckSlots(mm, 1, c.in)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestAChoiceThatLeavesNothingToChooseIsRefused(t *testing.T) {
	m := mustModel(t, "WBS04")
	m.Screens = []int{2}
	if _, err := CheckSlots(m, 1, []SlotInput{{UserID: 1, ShortName: "A", Screens: "2"}}); err == nil || !strings.Contains(err.Error(), "no choice") {
		t.Fatal(err)
	}
}
