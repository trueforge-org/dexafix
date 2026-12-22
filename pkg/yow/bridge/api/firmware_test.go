package bridgeapi

import (
	"strings"
	"testing"
)

func TestAFirmwareIdentityIsChecked(t *testing.T) {
	good := FirmwareIdentity{MAC: "00:24:e4:aa:bb:cc", Secret: "0123456789abcdef", ModelCode: "WBS06", CurrentFirmware: 1181}
	if err := good.Valid(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*FirmwareIdentity){
		"mac":           func(i *FirmwareIdentity) { i.MAC = "x" },
		"secret":        func(i *FirmwareIdentity) { i.Secret = "0123456789abcdeg" },
		"model":         func(i *FirmwareIdentity) { i.ModelCode = "WBS05S" },
		"low version":   func(i *FirmwareIdentity) { i.CurrentFirmware = -1 },
		"high version":  func(i *FirmwareIdentity) { i.CurrentFirmware = 65536 },
		"low maker":     func(i *FirmwareIdentity) { i.ManufacturerID = -1 },
		"too big maker": func(i *FirmwareIdentity) { i.ManufacturerID = 1 << 31 },
	} {
		bad := good
		change(&bad)
		if err := bad.Valid(); err == nil || strings.Contains(err.Error(), good.Secret) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyAddressesOfTheFirmwareHostAreAccepted(t *testing.T) {
	u, err := ParseFirmwareURL("https://cdnfw.withings.net/a/b.bin#f", "https")
	if err != nil || u.String() != "https://cdnfw.withings.net/a/b.bin" {
		t.Fatalf("%v %v", u, err)
	}
	for _, raw := range []string{
		"http://cdnfw.withings.net/a.bin", "https://cdnfw.withings.net:444/a.bin", "https://u@cdnfw.withings.net/a.bin",
		"https://cdnfw.withings.net.evil.example/a.bin", "https://scalews.withings.net/a.bin", "https://cdnfw.withings.net/",
		"https://cdnfw.withings.net/" + strings.Repeat("a", 1100), "://", "cdnfw.withings.net/a.bin",
	} {
		if _, err := ParseFirmwareURL(raw, "https"); err == nil {
			t.Errorf("accepted %.80s", raw)
		}
	}
}
