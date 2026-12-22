package yowcommon

import (
	"reflect"
	"testing"
)

func TestRegistryHasTheSevenModelsOfTheDesign(t *testing.T) {
	var names []string
	for _, m := range Models() {
		names = append(names, m.Name)
	}
	want := []string{"WBS13", "WBS05", "WBS05S", "WBS04", "WBS06", "WS30", "WS50"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("%v", names)
	}
}

func TestModelsMatchYOWsRegistry(t *testing.T) {
	type row struct {
		hash       Hash
		length     int
		method     bool
		transport  Transport
		host       int
		local      bool
		classicRos bool
		gates      bool
		appends    bool
		bd         bool
		replay     bool
		ind        Ind
		fm         int
		boot       int
		fw         []int
		nl         bool
	}
	want := map[string]row{
		"WBS13":  {SHA256, 64, true, BLE, 48, true, false, false, false, false, false, IndShort, 3, 2, []int{100, 101, 102, 103}, true},
		"WBS05":  {SHA256, 64, true, BLE, 48, true, false, false, false, false, false, IndFull, 3, 6, []int{1651, 100}, true},
		"WBS05S": {SHA256, 64, true, BLE, 48, true, false, false, false, false, false, IndFull, 3, 8, []int{171, 100}, true},
		"WBS04":  {SHA256, 64, true, BLE, 48, false, false, false, true, true, false, IndFull, 131, 12, []int{2231, 100, 101, 102}, true},
		"WBS06":  {SHA256, 64, true, BLE, 48, false, false, false, true, false, true, IndFull, 3, 4, []int{1181, 123, 124, 125, 126, 127}, true},
		"WS30":   {MD5, 32, false, Classic, 59, false, false, true, false, false, false, IndNone, 3, 15, []int{921, 100, 101, 102}, false},
		"WS50":   {MD5, 32, false, Classic, 59, false, true, true, false, false, false, IndNone, 3, 12, []int{1721, 1023}, false},
	}
	for _, m := range Models() {
		w := want[m.Name]
		got := row{m.Hash, m.HashLength, m.SendsHashMethod, m.Transport, m.HostnameLimit, m.LocalRoster, m.ClassicRoster,
			m.ClassicGates, m.AppendsLocalUsers, m.SendsBirthDate, m.ReplaysFixtures, m.Ind, m.RosterFeatureMask, m.Bootloader, m.EnrolledFirmware, m.TrailingNewline}
		if !reflect.DeepEqual(got, w) {
			t.Errorf("%s: %+v, want %+v", m.Name, got, w)
		}
		if m.Classic() != (m.Transport == Classic) || (m.Classic() && m.ExportFormat != "YOW-Classic-device-v1") || (!m.Classic() && m.ExportFormat != "YOW-BLE-device-v1") {
			t.Errorf("%s: transport/export", m.Name)
		}
	}
}

func TestLookupAcceptsOurNameAndYOWsKeyAndCopies(t *testing.T) {
	for _, name := range []string{"WS30", "WBS03"} {
		m, ok := Lookup(name)
		if !ok || m.Name != "WS30" || m.YOWKey != "WBS03" {
			t.Errorf("%s: %+v %v", name, m, ok)
		}
	}
	if _, ok := Lookup("WBS99"); ok {
		t.Error("unknown model found")
	}
	m, _ := Lookup("WBS04")
	m.EnrolledFirmware[0] = 1
	m.Screens[0] = 1
	again, _ := Lookup("WBS04")
	if again.EnrolledFirmware[0] != 2231 || again.Screens[0] != 3 {
		t.Error("Lookup shares memory with the registry")
	}
	if ws, _ := Lookup("WS30"); ws.Screens != nil {
		t.Errorf("a model without a screen choice has Screens %v", ws.Screens)
	}
	all := Models()
	all[0].OwnerFirmware[0] = 7
	if Models()[0].OwnerFirmware[0] != 100 {
		t.Error("Models shares memory")
	}
}

func TestBodyPlusAndAppendsLocalUsers(t *testing.T) {
	for name, want := range map[string]bool{"WBS05": true, "WBS05S": true, "WBS13": false, "": false} {
		if IsBodyPlus(name) != want {
			t.Errorf("IsBodyPlus(%q)", name)
		}
	}
	// YOW's set is {WBS06, WBS04}: WS-50 has a roster but is not in it.
	for name, want := range map[string]bool{"WBS06": true, "WBS04": true, "WS50": false, "WBS02": false, "WBS13": false, "nope": false} {
		if AppendsLocalUsers(name) != want {
			t.Errorf("AppendsLocalUsers(%q)", name)
		}
	}
}

func TestSessionShapeFlags(t *testing.T) {
	cases := []struct {
		name              string
		rosterEnabled     bool
		wantRoster        bool
		hasTZ, wantCTP    bool
		screensFromRoster bool
	}{
		{"WBS13", false, true, false, true, true},
		{"WBS06", false, false, false, true, false},
		{"WBS06", true, true, false, true, false},
		{"WBS04", false, false, false, true, true},
		{"WS30", true, false, false, false, false},
		{"WS30", true, false, true, true, false},
		{"WS50", false, false, false, false, false},
		{"WS50", true, true, true, true, false},
	}
	for _, c := range cases {
		m, _ := Lookup(c.name)
		if m.SendsRoster(c.rosterEnabled) != c.wantRoster || m.SendsTimeZone(c.hasTZ) != c.wantCTP || m.ScreensFromRoster() != c.screensFromRoster {
			t.Errorf("%+v", c)
		}
	}
}

func TestCanonicalMACAndSameHex(t *testing.T) {
	for in, want := range map[string]string{
		"00:24:e4:aa:bb:cc": "0024E4AABBCC", "00-24-E4-AA-BB-CC": "0024E4AABBCC", "0024e4aabbcc": "0024E4AABBCC",
		" 0024e4aabbcc\n": "0024E4AABBCC", "00:24-e4:aa:bb:cc": "0024E4AABBCC",
	} {
		if got, ok := CanonicalMAC(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "0024e4aabbc", "0024e4aabbcc0", "00:24:e4:aa:bb", "00:24:e4:aa:bb:cg", "00_24_e4_aa_bb_cc"} {
		if got, ok := CanonicalMAC(in); ok || got != "" {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
	if !SameHex("ab12", "ab12") || SameHex("ab12", "ab13") || SameHex("ab12", "ab123") || SameHex("", "a") {
		t.Error("SameHex")
	}
	if !SameHex("", "") {
		t.Error("two empty strings are equal")
	}
}
