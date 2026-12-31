package yowprofile

import (
	"reflect"
	"testing"
)

func TestRegistryHasTheProfilesOfTheDesign(t *testing.T) {
	var names []string
	for _, p := range Profiles() {
		names = append(names, p.Name)
		if p.Classic() != (p.Transport == Classic) || (p.Classic() && p.ExportFormat != "YOW-Classic-device-v1") || (!p.Classic() && p.ExportFormat != "YOW-BLE-device-v1") {
			t.Errorf("%s: transport/export", p.Name)
		}
		if p.DetectionOnly != (p.Name == "WBS12") {
			t.Errorf("%s: detection-only", p.Name)
		}
		if p.Name == "WBS08" && !p.RequiresClientCert {
			t.Error("WBS08 lookup does not ask for its client certificate")
		}
	}
	want := []string{"WBS13", "WBS05", "WBS05S", "WBS04", "WBS06", "WBS08", "WBS12", "WS30", "WS50"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("%v", names)
	}
}

func TestLookupAcceptsOurNameAndYOWsKeyAndCopies(t *testing.T) {
	for _, name := range []string{"WS30", "WBS03"} {
		p, ok := Lookup(name)
		if !ok || p.Name != "WS30" || p.YOWKey != "WBS03" {
			t.Errorf("%s: %+v %v", name, p, ok)
		}
	}
	if _, ok := Lookup("WBS99"); ok {
		t.Error("unknown model found")
	}
	p, _ := Lookup("WBS04")
	p.EnrolledFirmware[0] = 1
	if again, _ := Lookup("WBS04"); again.EnrolledFirmware[0] != 2231 {
		t.Error("Lookup shares memory with the registry")
	}
	all := Profiles()
	all[0].OwnerFirmware[0] = 7
	if Profiles()[0].OwnerFirmware[0] != 100 {
		t.Error("Profiles shares memory")
	}
}

func TestCanonicalMAC(t *testing.T) {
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
}
