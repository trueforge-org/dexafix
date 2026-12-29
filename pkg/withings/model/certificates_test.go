package devicemodel

import (
	"slices"
	"testing"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// Every model DexaFix knows either gets a certificate or speaks no TLS at all.
func TestEveryModelThatCanUseTLSHasACertificate(t *testing.T) {
	devices := map[string]DeviceCertificate{}
	for _, d := range DeviceCertificates() {
		if _, dup := devices[d.Folder()]; dup {
			t.Errorf("%s is listed twice", d.Device)
		}
		devices[d.Folder()] = d
		if d.Anchored() != (d.CommonName != "") {
			t.Errorf("%s: kind %s with name %q", d.Device, d.Kind, d.CommonName)
		}
	}
	for _, p := range yowprofile.Profiles() {
		if _, listed := devices[DeviceCertificate{Device: p.Name}.Folder()]; listed == p.Classic() {
			t.Errorf("%s: listed %v, plain HTTP only %v", p.Name, listed, p.Classic())
		}
	}
	// The analysed scales, and the one whose stock CA is spelled differently.
	for _, name := range []string{"wbs04", "wbs05", "wbs05s", "wbs06", "wbs13", "wsm02", "wup01"} {
		if d := devices[name]; !d.Analysed || d.Kind != CertCompact {
			t.Errorf("%s: %+v", name, d)
		}
	}
	for _, name := range []string{"wbp02", "wsd01-xmpp"} {
		if d := devices[name]; !d.Analysed || d.Kind != CertPinned || d.CommonName != "xmpp.withings.net" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if d := devices["wsd01"]; d.Kind != CertRSA {
		t.Errorf("wsd01: %+v", d)
	}
	if devices["wbs05s"].CommonName != "WBS05s" {
		t.Errorf("WBS05S: %q", devices["wbs05s"].CommonName)
	}
}

func TestDeviceCertificatesIsACopy(t *testing.T) {
	got := DeviceCertificates()
	got[0].Device = "changed"
	if slices.ContainsFunc(DeviceCertificates(), func(d DeviceCertificate) bool { return d.Device == "changed" }) {
		t.Error("the list was changed from outside")
	}
}
