package cmd

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// This file makes a certificate for each device that could verify this server, with the CA it would
// have to trust. No process reads them and no firmware carries these CAs yet. They stay in the host
// directory:
//
//	devices/<model>/        ca.pem, ca.der, ca.pub.pem, fullchain.pem, privkey.pem
//	device_ca_keys/<model>.pem
//
// A model with a compact CA of its own keeps that CA as publicCA keeps ours: made once, never
// replaced. Its key is in a folder apart, so that a model's folder can be mounted somewhere without it.
//
// This file is a mount file for pkg/withings (the list of devices).
const (
	dirDevices      = "devices"
	dirDeviceCAKeys = "device_ca_keys"

	fileDeviceCA    = "ca.pem"
	fileDeviceCADER = "ca.der"
	fileDeviceCAPub = "ca.pub.pem"
)

// deviceDirs lists the folders in the host directory, the parents first.
func (o initOptions) deviceDirs() []string {
	out := []string{filepath.Join(o.hostDir, dirDevices), filepath.Join(o.hostDir, dirDeviceCAKeys)}
	for _, d := range devicemodel.DeviceCertificates() {
		out = append(out, o.deviceDir(d))
	}
	return out
}

func (o initOptions) deviceDir(d devicemodel.DeviceCertificate) string {
	return filepath.Join(o.hostDir, dirDevices, d.Folder())
}

// issueDevices makes what is missing or out of date for every device. The names in the server
// certificates are those of the YOW gateway, which is where devices reach this server.
func (o initOptions) issueDevices(ours *mtls.CA, oursPEM string) error {
	names, err := mtls.ServerNames(o.yowNames)
	if err != nil {
		return fmt.Errorf("--yow-name: %w", err)
	}
	for _, d := range devicemodel.DeviceCertificates() {
		if err := o.issueDevice(d, ours, oursPEM, names); err != nil {
			return err
		}
	}
	return nil
}

func (o initOptions) issueDevice(d devicemodel.DeviceCertificate, ours *mtls.CA, oursPEM string, names []string) error {
	dir := o.deviceDir(d)
	ca, caPEM, madeCA := ours, oursPEM, false
	if d.Kind == devicemodel.CertCompact {
		var err error
		if ca, caPEM, madeCA, err = o.deviceCA(d); err != nil {
			return err
		}
	}
	caPEM = strings.TrimSpace(caPEM) + "\n"
	publicKey, der, err := mtls.PublicKeyPEM(caPEM)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Join(dir, fileDeviceCA), err)
	}
	changed := madeCA
	for _, f := range [][2]string{{fileDeviceCA, caPEM}, {fileDeviceCADER, string(der)}, {fileDeviceCAPub, publicKey}} {
		written, err := o.shareExact(dir, f[0], f[1])
		if err != nil {
			return err
		}
		changed = changed || written
	}

	var fit, left []string
	algorithm := x509.ECDSA
	switch d.Kind {
	case devicemodel.CertCompact:
		fit, left = ca.FitCompactNames(names, o.validity)
		algorithm = x509.Ed25519
	case devicemodel.CertRSA:
		fit, algorithm = names, x509.RSA
	default:
		fit = names
	}
	cert, err := existing(dir, fileProxyCert)
	if err != nil {
		return err
	}
	key, err := existing(dir, fileProxyKey)
	if err != nil {
		return err
	}
	if !isFor(cert, key, algorithm) || !ca.Current(cert, key, fit, o.validity/2) {
		switch d.Kind {
		case devicemodel.CertCompact:
			cert, key = ca.IssueCompactServer(fit, o.validity)
		case devicemodel.CertRSA:
			cert, key = ca.IssueRSAServer(fit, "DexaFix "+d.Device, o.validity)
		default:
			cert, key = ca.IssueServer(fit, "DexaFix "+d.Device, o.validity)
		}
		for _, f := range [][2]string{{fileProxyKey, key}, {fileProxyCert, cert}} {
			if err := o.writeAtomic(dir, f[0], f[1], 0o400, true); err != nil {
				return err
			}
		}
		changed = true
	}

	state := "kept      "
	if changed {
		state = "issued    "
	}
	note := ""
	if len(left) > 0 {
		note = fmt.Sprintf(" (no room in the certificate for %s)", strings.Join(left, ", "))
	}
	o.say("%s%s%s", state, dir, note)
	return nil
}

// isFor reports whether cert and key are a pair with a key of the algorithm.
func isFor(cert, key string, algorithm x509.PublicKeyAlgorithm) bool {
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	return err == nil && pair.Leaf.PublicKeyAlgorithm == algorithm
}

// shareExact puts content in dir/name, byte for byte, unless it is there already. ca.der is binary, so
// the trimming that share does would damage it.
func (o initOptions) shareExact(dir, name, content string) (bool, error) {
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err == nil && string(got) == content {
		return false, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return true, o.writeAtomic(dir, name, content, 0o400, true)
}

// deviceCA returns the compact CA of a model, making it when there is none. One that exists is never
// replaced: it may be in a device's firmware.
func (o initOptions) deviceCA(d devicemodel.DeviceCertificate) (ca *mtls.CA, certPEM string, made bool, err error) {
	dir, keyDir, keyName := o.deviceDir(d), filepath.Join(o.hostDir, dirDeviceCAKeys), d.Folder()+".pem"
	certPath, keyPath := filepath.Join(dir, fileDeviceCA), filepath.Join(keyDir, keyName)
	cert, err := existing(dir, fileDeviceCA)
	if err != nil {
		return nil, "", false, err
	}
	key, err := existing(keyDir, keyName)
	if err != nil {
		return nil, "", false, err
	}
	made = cert == "" && key == ""
	if made {
		cert, key = mtls.NewCompactCA(d.CommonName)
		if err := o.writeAtomic(keyDir, keyName, key, 0o400, true); err != nil {
			return nil, "", false, err
		}
	} else if cert == "" || key == "" {
		return nil, "", false, fmt.Errorf("only one of %s and %s is there: put the other back from your backup, or delete both to get a new CA for this device", certPath, keyPath)
	}
	if ca, err = mtls.ParseCompactCA(cert, key); err != nil {
		return nil, "", false, fmt.Errorf("%s and %s: %w; put them back from your backup, or delete both to get a new CA for this device", certPath, keyPath, err)
	}
	return ca, cert, made, nil
}
