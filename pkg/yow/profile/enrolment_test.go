package yowprofile_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

var recordNow = time.Unix(1766000000, 0)

func sampleRecord(m yowprofile.Profile, fw int) map[string]any {
	names := map[string]string{"WBS06": "Body", "WS30": "WS-30", "WS50": "Withings WS50", "WBS04": "Body Cardio", "WBS05": "Body+", "WBS05S": "Body+", "WBS13": "Body Smart", "WBS08": "Body Scan"}
	r := map[string]any{
		"format": m.ExportFormat, "model": m.YOWKey, "name": names[m.Name], "mac": "02:00:00:00:00:01",
		"session_secret": "0123456789abcdef", "hardware_version": 0xffffff, "bootloader_version": m.Bootloader,
		"firmware_version": fw, "rescue_version": 0xffffff, "captured_at": recordNow.Unix() - 10,
	}
	if m.Classic() {
		r["hardware_version"] = 1
	}
	return r
}

func enc(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEveryModelAndFirmwareEnrols(t *testing.T) {
	for _, m := range yowprofile.Profiles() {
		for _, fw := range m.EnrolledFirmware {
			rec, err := yowprofile.ParseRecord(enc(t, sampleRecord(m, fw)), recordNow)
			if err != nil {
				t.Fatalf("%s %d: %v", m.Name, fw, err)
			}
			if rec.Model.Name != m.Name || rec.MAC != "020000000001" || rec.FirmwareVersion != fw || rec.Secret != "0123456789abcdef" {
				t.Fatalf("%s %d: %+v", m.Name, fw, rec)
			}
		}
	}
}

func mustModel(t *testing.T, n string) yowprofile.Profile {
	t.Helper()
	m, ok := yowprofile.Lookup(n)
	if !ok {
		t.Fatal(n)
	}
	return m
}

func TestAnEarlyWS50RecordWithTheProductNameAsModelIsAccepted(t *testing.T) {
	m := mustModel(t, "WS50")
	r := sampleRecord(m, 1721)
	r["model"] = "WS50"
	if rec, err := yowprofile.ParseRecord(enc(t, r), recordNow); err != nil || rec.Model.Name != "WS50" {
		t.Fatal(rec, err)
	}
}

func TestRecordsAreRefused(t *testing.T) {
	ble, classic := mustModel(t, "WBS13"), mustModel(t, "WS50")
	big := sampleRecord(ble, 103)
	big["wifi_ssid"] = strings.Repeat("x", 5000)
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"empty", nil, "at most 4 KB"},
		{"too big", enc(t, big), "at most 4 KB"},
		{"not json", []byte("{"), "not valid JSON"},
		{"no name", enc(t, without(sampleRecord(ble, 103), "name")), "Unsupported"},
		{"unknown model", enc(t, with(sampleRecord(ble, 103), "model", "WBS99")), "Unsupported"},
		{"sleep mat is not a scale", enc(t, with(sampleRecord(ble, 103), "model", "WSM02")), "Unsupported"},
		{"wrong format", enc(t, with(sampleRecord(ble, 103), "format", "YOW-Classic-device-v1")), "Unsupported"},
		{"wrong name", enc(t, with(sampleRecord(ble, 103), "name", "Body")), "Unsupported"},
		{"bad mac", enc(t, with(sampleRecord(ble, 103), "mac", "xyz")), "Invalid MAC"},
		{"bad secret", enc(t, with(sampleRecord(ble, 103), "session_secret", "")), "Invalid device secret"},
		{"short secret", enc(t, with(sampleRecord(ble, 103), "session_secret", "0123")), "Invalid device secret"},
		{"missing version", enc(t, without(sampleRecord(ble, 103), "hardware_version")), "Invalid device hardware_version"},
		{"fractional version", []byte(strings.Replace(string(enc(t, sampleRecord(ble, 103))), `"firmware_version":103`, `"firmware_version":103.5`, 1)), "Invalid device firmware_version"},
		{"negative version", enc(t, with(sampleRecord(ble, 103), "bootloader_version", -1)), "Invalid device bootloader_version"},
		{"huge version", enc(t, with(sampleRecord(ble, 103), "rescue_version", 1<<33)), "Invalid device rescue_version"},
		{"no capture time", enc(t, without(sampleRecord(ble, 103), "captured_at")), "Invalid device captured_at"},
		{"zero capture time", enc(t, with(sampleRecord(ble, 103), "captured_at", 0)), "capture time"},
		{"future capture time", enc(t, with(sampleRecord(ble, 103), "captured_at", recordNow.Unix()+301)), "capture time"},
		{"ble hardware", enc(t, with(sampleRecord(ble, 103), "hardware_version", 0)), "BLE identity"},
		{"ble bootloader", enc(t, with(sampleRecord(ble, 103), "bootloader_version", 99)), "BLE identity"},
		{"ble firmware", enc(t, with(sampleRecord(ble, 103), "firmware_version", 65535)), "BLE identity"},
		{"classic bootloader", enc(t, with(sampleRecord(classic, 1721), "bootloader_version", 1)), "Classic identity"},
		{"classic firmware", enc(t, with(sampleRecord(classic, 1721), "firmware_version", 5)), "Classic identity"},
		{"long ssid", enc(t, with(sampleRecord(ble, 103), "wifi_ssid", strings.Repeat("x", 33))), "SSID"},
		{"transport without host", enc(t, with(sampleRecord(ble, 103), "owner_transport", "http")), "requires a host"},
		{"host without transport", enc(t, with(sampleRecord(ble, 103), "owner_host", "yow.example")), "Invalid owner"},
		{"bad host", enc(t, with(with(sampleRecord(ble, 103), "owner_host", "bad host!"), "owner_transport", "http")), "Invalid owner"},
		{"long host", enc(t, with(with(sampleRecord(ble, 103), "owner_host", strings.Repeat("a", 49)), "owner_transport", "http")), "Invalid owner"},
		{"ble ftp", enc(t, with(with(sampleRecord(ble, 103), "owner_host", "yow.example"), "owner_transport", "ftp")), "Invalid owner"},
		{"classic https", enc(t, with(with(sampleRecord(classic, 1023), "owner_host", "yow.example"), "owner_transport", "https")), "Invalid owner"},
		{"classic upper case host", enc(t, with(with(sampleRecord(classic, 1023), "owner_host", "YOW.example"), "owner_transport", "http")), "Invalid owner"},
		{"classic owner firmware", enc(t, with(with(sampleRecord(classic, 1721), "owner_host", "yow.example"), "owner_transport", "http")), "Invalid owner"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := yowprofile.ParseRecord(c.raw, recordNow)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestTheOwnerTargetAndSSIDAreKept(t *testing.T) {
	ble, classic := mustModel(t, "WBS13"), mustModel(t, "WS50")
	r := with(with(with(sampleRecord(ble, 103), "owner_host", "YOW.example"), "owner_transport", "https"), "wifi_ssid", "home")
	rec, err := yowprofile.ParseRecord(enc(t, r), recordNow)
	if err != nil || rec.OwnerHost != "YOW.example" || rec.OwnerTransport != "https" || rec.WifiSSID != "home" {
		t.Fatal(rec, err)
	}
	r = with(with(sampleRecord(classic, 1023), "owner_host", "yow.example"), "owner_transport", "http")
	if rec, err = yowprofile.ParseRecord(enc(t, r), recordNow); err != nil || rec.OwnerTransport != "http" {
		t.Fatal(rec, err)
	}
}

func with(m map[string]any, k string, v any) map[string]any { m[k] = v; return m }

func without(m map[string]any, k string) map[string]any { delete(m, k); return m }
