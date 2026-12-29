//go:build linux

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// A full disk stops init at a device's CA key or server key, and leaves neither half written.
func TestSecretsInitStopsWhenADeviceKeyCannotBeWritten(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	dev := devicemodel.DeviceCertificates()[0]
	leafKey := filepath.Join(o.deviceDir(dev), fileProxyKey)
	caKey := filepath.Join(d["host"], dirDeviceCAKeys, dev.Folder()+".pem")
	for name, gone := range map[string][]string{
		"the server key": {leafKey},
		"the CA key":     {leafKey, caKey, filepath.Join(o.deviceDir(dev), fileDeviceCA)},
	} {
		for _, f := range gone {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		var err error
		withFileSizeLimit(t, func() { err = o.issueDevice(dev, nil, "", nil) })
		if err == nil {
			t.Fatalf("%s: a write on a full disk was reported as done", name)
		}
		if _, err := os.Stat(gone[len(gone)-1]); !os.IsNotExist(err) {
			t.Errorf("%s: %s exists: %v", name, gone[len(gone)-1], err)
		}
	}
}
