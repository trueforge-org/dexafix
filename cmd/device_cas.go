package cmd

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	mainbackend "github.com/trueforge-org/dexafix/pkg/backend/main"
)

func addDeviceCAsFlag(c *cobra.Command) {
	c.Flags().String("device-cas-file", envOr("DEXAFIX_DEVICE_CAS_FILE", ""), "the CAs dexafix secrets init made for the device models (PEM, never their keys); Admin -> Overlays then offers them to put in firmware")
}

// deviceCAs reads the file of public CAs that secrets init puts in the api directory. Each is known by
// its common name, which is the name of its folder in devices/. Without the flag there are none.
func deviceCAs(cmd *cobra.Command) ([]mainbackend.DeviceCA, error) {
	path, _ := cmd.Flags().GetString("device-cas-file")
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("--device-cas-file: %w", err)
	}
	var out []mainbackend.DeviceCA
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		if block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("--device-cas-file: it holds a %s; only certificates belong in it", block.Type)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("--device-cas-file: %w", err)
		}
		out = append(out, mainbackend.DeviceCA{Folder: strings.ToLower(cert.Subject.CommonName), PEM: string(pem.EncodeToMemory(block))})
	}
	if len(out) == 0 {
		return nil, errors.New("--device-cas-file: there is no certificate in it")
	}
	return out, nil
}
