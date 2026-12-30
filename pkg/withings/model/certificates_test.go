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
	for _, name := range []string{"wbs04", "wbs05", "wbs05s", "wbs06", "wbs08", "wbs13", "wsm02", "wup01"} {
		if d := devices[name]; !d.Analysed || d.Kind != CertCompact {
			t.Errorf("%s: %+v", name, d)
		}
	}
	for _, name := range []string{"wbp02", "wsd01-xmpp"} {
		if d := devices[name]; !d.Analysed || d.Kind != CertPinned || d.CommonName != "xmpp.withings.net" {
			t.Errorf("%s: %+v", name, d)
		}
	}
	for _, name := range []string{"wsd01", "wbs04-rsa", "wsm02-rsa"} {
		if d := devices[name]; d.Kind != CertRSA || d.Analysed {
			t.Errorf("%s: %+v", name, d)
		}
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

// A pinned certificate is for the name in the firmware, so a model that has nothing else gets no host.
func TestHostModelsAreThoseWhoseCertificateCanCarryAHostName(t *testing.T) {
	got := HostModels()
	seen := map[string]bool{}
	for _, m := range got {
		if seen[m] {
			t.Errorf("%s is listed twice", m)
		}
		seen[m] = true
	}
	for model, want := range map[string]bool{"WBS04": true, "WBS08": true, "WBS13": true, "WSM02": true, "WSD01": true, "WBP01": false, "WBP02": false, "WBS03": false} {
		if seen[model] != want {
			t.Errorf("%s can have a host: %v, want %v", model, seen[model], want)
		}
	}
}
