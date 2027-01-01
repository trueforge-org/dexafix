package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/scale/tcpscale"
	"github.com/trueforge-org/dexafix/pkg/yow/bridge/sleep"
	"github.com/trueforge-org/dexafix/pkg/yow/yowtest/matwppsim"
)

func simulatedMat(t *testing.T, o matwppsim.Options) *tcpscale.Backend {
	t.Helper()
	mat, err := matwppsim.New(o)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- mat.Serve(ln) }()
	t.Cleanup(func() {
		_ = ln.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return tcpscale.New(ln.Addr().String())
}

func settings(t *testing.T, backend *tcpscale.Backend, extra ...string) (int, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	args := append([]string{"settings", "--target=prompt", "--allow-os-pairing", "--duration=1s"}, extra...)
	code := runCommand(context.Background(), args, strings.NewReader("1\n"), &out, &stderr, backend, nil)
	return code, out.String() + stderr.String()
}

func TestSettingsShowsWhatTheMatStoresAndChecksIt(t *testing.T) {
	backend := simulatedMat(t, matwppsim.Options{Firmware: 129})
	ctx := context.Background()
	session := sleep.New(sleep.Options{})
	if err := backend.Scan(ctx, func(c scale.Candidate) {
		transport, err := backend.Connect(ctx, c.DeviceID, session.Receive, session.Disconnected)
		if err != nil {
			t.Fatal(err)
		}
		session.Attach(transport)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := session.SetServer(ctx, "mat.example.com", "https"); err != nil {
		t.Fatal(err)
	}
	if _, err := session.SetWifi(ctx, "HomeNet", "password123"); err != nil {
		t.Fatal(err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}

	code, text := settings(t, backend, "--expect-server=https://mat.example.com", "--expect-ssid=HomeNet")
	if code != 0 || strings.Count(text, "  OK") != 2 || !strings.Contains(text, "-48 dBm") || strings.Contains(text, "password123") {
		t.Fatalf("matching settings: %d\n%s", code, text)
	}
	code, text = settings(t, backend, "--expect-server=https://other.example.com")
	if code != 1 || !strings.Contains(text, `WRONG, expected "https://other.example.com"`) {
		t.Fatalf("another server: %d\n%s", code, text)
	}
}

func TestSettingsOfAMatThatCannotShowThem(t *testing.T) {
	for _, test := range []struct {
		name    string
		options matwppsim.Options
		want    string
	}{
		{"stock firmware", matwppsim.Options{}, "none, this is stock firmware"},
		{"account key stored", matwppsim.Options{Firmware: 129, Linked: true}, "asks for authentication"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code, text := settings(t, simulatedMat(t, test.options))
			if code != 1 || !strings.Contains(text, test.want) {
				t.Fatalf("%d\n%s", code, text)
			}
		})
	}
	if code, _ := settings(t, simulatedMat(t, matwppsim.Options{}), "--full"); code != 2 {
		t.Fatal("--full must be refused")
	}
}

func writeKeyFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "account-key")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOwnerSuppliedKeyUnlocksStoredAndNetworkDiagnostics(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef"
	const neighbor = "NeighborNet"
	const password = "password123"
	backend := simulatedMat(t, matwppsim.Options{
		Layout: matwppsim.LayoutModel63, Firmware: 129,
		MAC: "24:E4:2F:5A:12:34", Secret: "1122334455667788",
		Linked: true, AccountSecret: key, UserID: 7,
		ServerHost: "mat.example.com:443", ServerScheme: "https", SSID: "HomeNet", Password: password,
		Networks: []matwppsim.WifiNetwork{
			{SSID: "HomeNet", RSSI: -48, AuthFlags: 0x0008, Password: password},
			{SSID: neighbor, RSSI: -71, AuthFlags: 0x0020},
		},
	})
	keyPath := writeKeyFile(t, key+"\n")
	reportPath := filepath.Join(t.TempDir(), "sleep-mat-report.json")
	code, text := settings(t, backend, "--account-key-file="+keyPath, "--json", "--output="+reportPath,
		"--expect-server=https://mat.example.com:443", "--expect-ssid=HomeNet")
	if code != 0 || strings.Contains(text, `"authentication"`) {
		t.Fatalf("keyed report: %d\n%s", code, text)
	}
	info, err := os.Stat(reportPath)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("private report: %v %v", info, err)
	}
	report, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(report)
	for _, want := range []string{
		`"authentication":"accepted"`, `"status":"ok"`, `"host":"mat.example.com:443"`, `"transport":"https"`,
		`"savedSsid":"HomeNet"`, `"savedMatch"`, `"security":"WPA2"`, `"authFlags":8`,
		`"firmware":129`, `"bootloader":6`, `"wppIncomingMetadata"`, `"wppOutgoingMetadata"`,
		`complete-frames=`, `DHCP lease`,
	} {
		if !strings.Contains(encoded, want) {
			t.Errorf("report lacks %q: %s", want, encoded)
		}
	}
	for _, secret := range []string{key, password, "24e42f5a1234", "24E42F5A1234", "1122334455667788", neighbor} {
		if strings.Contains(encoded, secret) {
			t.Errorf("report leaked %q", secret)
		}
	}
	// An explicit option expands the scan summary. It contains no passwords or raw frames.
	code, text = settings(t, backend, "--account-key-file="+keyPath, "--json", "--nearby-networks")
	if code != 0 || !strings.Contains(text, neighbor) || strings.Contains(text, password) {
		t.Fatalf("nearby networks: %d\n%s", code, text)
	}
}

func TestSettingsWithWrongOrMissingKey(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef"
	backend := simulatedMat(t, matwppsim.Options{Firmware: 129, Linked: true, AccountSecret: key,
		ServerHost: "mat.example.com", ServerScheme: "https", SSID: "HomeNet", Password: "password123"})
	code, text := settings(t, backend, "--account-key-file="+writeKeyFile(t, strings.Repeat("0", 32)), "--json")
	if code != 1 || !strings.Contains(text, `"authentication":"key-refused"`) || strings.Contains(text, key) {
		t.Fatalf("wrong key: %d\n%s", code, text)
	}
	code, text = settings(t, backend, "--json")
	if code != 2 || !strings.Contains(text, "settings [--expect-server=URL]") {
		t.Fatalf("json without a key: %d\n%s", code, text)
	}
}

func TestSettingsKeyFileNeedsOneThirtyTwoDigitHexValue(t *testing.T) {
	const key = "0123456789abcdefABCDEF0123456789"
	for _, good := range []string{key, key + "\n", key + "\r\n"} {
		if got, err := loadSettingsKey(writeKeyFile(t, good)); err != nil || got != key {
			t.Errorf("good key: %q %v", got, err)
		}
	}
	dir := t.TempDir()
	for _, bad := range []string{"", "short", key + "\n\n", key + "x", "0123456789abcdef0123456789abcdeg", key[:31] + " ", "0123456789abcdef0123456789abcde\n"} {
		_, err := loadSettingsKey(writeKeyFile(t, bad))
		if err == nil || (bad != "" && strings.Contains(err.Error(), bad)) {
			t.Errorf("bad key %q: %v", bad, err)
		}
	}
	if _, err := loadSettingsKey(dir); err == nil {
		t.Error("a directory is not a key file")
	}
	if _, err := loadSettingsKey(filepath.Join(dir, "absent")); err == nil {
		t.Error("a missing file is not a key file")
	}
}
