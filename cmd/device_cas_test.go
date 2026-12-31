package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/store"
	"github.com/trueforge-org/dexafix/pkg/store/sqlstore"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

func deviceCAsCommand(path string) *cobra.Command {
	c := &cobra.Command{}
	addDeviceCAsFlag(c)
	_ = c.Flags().Set("device-cas-file", path)
	return c
}

func TestTheApiGetsTheCAsThatSecretsInitMadeForTheDevices(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	cas, err := deviceCAs(deviceCAsCommand(filepath.Join(d["api"], fileDeviceCAs)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, ca := range cas {
		got[ca.Folder] = strings.TrimSpace(ca.PEM)
	}
	want := 0
	for _, dev := range devicemodel.DeviceCertificates() {
		if dev.Kind != devicemodel.CertCompact {
			continue
		}
		want++
		if got[dev.Folder()] != readFile(t, filepath.Join(d["host"], dirDevices, dev.Folder()), fileDeviceCA) {
			t.Errorf("%s: the api did not get devices/%s/ca.pem", dev.Device, dev.Folder())
		}
	}
	if len(cas) != want {
		t.Errorf("the api got %d CAs, want %d", len(cas), want)
	}

	// Another run keeps the CAs, so the file stays as it is.
	before := readFile(t, d["api"], fileDeviceCAs)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, d["api"], fileDeviceCAs) != before {
		t.Error("a second run changed the CAs of the devices")
	}
}

func TestSecretsInitStopsWhenItCannotGiveTheApiTheDeviceCAs(t *testing.T) {
	o, d := testInit(t)
	if err := os.MkdirAll(filepath.Join(d["api"], fileDeviceCAs), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := o.run(); err == nil || !strings.Contains(err.Error(), fileDeviceCAs) {
		t.Fatalf("got %v", err)
	}
}

func TestDeviceCAsFileIsOptionalAndHoldsCertificatesOnly(t *testing.T) {
	if cas, err := deviceCAs(deviceCAsCommand("")); cas != nil || err != nil {
		t.Fatalf("without the flag: %v, %v", cas, err)
	}
	for name, tc := range map[string]struct{ content, want string }{
		"a private key":         {"-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n", "only certificates"},
		"a damaged certificate": {"-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n", "x509"},
		"no certificate":        {"nothing here\n", "no certificate"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := deviceCAs(deviceCAsCommand(writeSecretFile(t, tc.content))); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error about %q", err, tc.want)
			}
		})
	}
	t.Cleanup(func() { _ = serveAPICmd.Flags().Set("device-cas-file", "") })
	missing := filepath.Join(t.TempDir(), "missing")
	if err := runServe(t, "api", "--listen", ":0", "--device-cas-file", missing); err == nil || !strings.Contains(err.Error(), "device-cas-file") {
		t.Fatalf("serve api with a missing file: %v", err)
	}
}

// The CAs go from the real secrets init, through the file, into the library of a running api, where
// each is the content of the plans for its device.
func TestARunningApiOffersTheCAsOfSecretsInit(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serveAPICmd.Flags().Set("device-cas-file", "") })
	db, health := sqliteArgs(t), freeAddr(t)
	args := append([]string{"serve", "api", "--listen", "", "--internal-listen", freeAddr(t), "--health-listen", health,
		"--service-secret-file", writeSecretFile(t, strings.Repeat("s", 40)+"\n"),
		"--device-cas-file", filepath.Join(d["api"], fileDeviceCAs)}, db...)
	if err := runUntilServing(t, "http://"+health+"/readyz", args...); err != nil {
		t.Fatal(err)
	}
	st, err := sqlstore.Open(t.Context(), "sqlite", dsnOf(t, db))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	contents, err := st.ListOverlayContents(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string][]byte{}
	for _, c := range contents {
		if c.Source == store.OverlaySourceInit {
			offered[c.DeviceFolder] = c.Data
		}
	}
	for _, folder := range []string{"wbs08", "wbs13", "wsm02", "wup01"} {
		_, der, err := mtls.PublicKeyPEM(readFile(t, filepath.Join(d["host"], dirDevices, folder), fileDeviceCA))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(offered[folder], der) {
			t.Errorf("the library does not offer devices/%s/ca.pem", folder)
		}
	}
}

func dsnOf(t *testing.T, args []string) string {
	t.Helper()
	for i, a := range args {
		if a == "--dsn" {
			return args[i+1]
		}
	}
	t.Fatalf("no --dsn in %v", args)
	return ""
}
