package cmd

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// This file makes a certificate for each device that could verify this server, with the CA it would
// have to trust. They stay in the host directory, except for the certificates of the compact CAs: the
// api gets those in one file, device_cas, and can put them in firmware (pkg/overlay).
//
//	devices/<model>/        ca.pem, ca.der, ca.pub.pem, fullchain.pem, privkey.pem
//	device_ca_keys/<model>.pem
//
// A compact CA, or a pinned server certificate, of a model's own is kept as publicCA keeps ours: made
// once, never replaced. Its key is in a folder apart, so that a model's folder can be mounted somewhere
// without it (a pinned certificate is its own server certificate, so its folder holds the key too).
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

// parseDeviceNames reads the MODEL=HOST entries of --device-name. A model may appear more than once,
// to give its certificate several host names.
func parseDeviceNames(entries []string) (map[string][]string, error) {
	models := devicemodel.HostModels()
	known := map[string]bool{}
	for _, m := range models {
		known[m] = true
	}
	out := map[string][]string{}
	for _, e := range entries {
		if strings.TrimSpace(e) == "" {
			continue
		}
		model, host, ok := strings.Cut(e, "=")
		model, host = strings.TrimSpace(model), strings.TrimSpace(host)
		if !ok || model == "" || host == "" {
			return nil, fmt.Errorf("--device-name %q: write MODEL=HOST, such as WBS13=wbs13.example.com", e)
		}
		if !known[model] {
			return nil, fmt.Errorf("--device-name %q: %q is not a model that can have a host name of its own; use one of %s", e, model, strings.Join(models, ", "))
		}
		if _, err := mtls.ServerNames([]string{host}); err != nil {
			return nil, fmt.Errorf("--device-name %q: %w", e, err)
		}
		out[model] = append(out[model], host)
	}
	return out, nil
}

// deviceNamesFor returns the host names the server certificate of a device's model is for, and the
// flag they come from for an error message. A model with entries of its own gets those; otherwise the
// Sleep mat models get --wsm02-name and every other model the YOW gateway's names (--yow-name).
func (o initOptions) deviceNamesFor(model string) (names []string, flag string) {
	if own := o.deviceNames[model]; len(own) > 0 {
		return own, "--device-name " + model
	}
	if model == "WSM02" || model == "WUP01" {
		return o.wsm02Names, "--wsm02-name"
	}
	return o.yowNames, "--yow-name"
}

// deviceHostNames lists every host name given with --device-name, in a stable order.
func (o initOptions) deviceHostNames() (out []string) {
	for _, m := range devicemodel.HostModels() {
		out = append(out, o.deviceNames[m]...)
	}
	return out
}

// issueDevices makes what is missing or out of date for every device. The names in a server
// certificate are the model's own (--device-name) when given, or else those of the YOW gateway,
// which is where devices reach this server, or the Sleep mat's (--wsm02-name). The api gets the
// certificates (never the keys) of the compact CAs, to put them in firmware.
func (o initOptions) issueDevices(ours *mtls.CA, oursPEM string) error {
	var cas []string
	for _, d := range devicemodel.DeviceCertificates() {
		f, flag := o.deviceNamesFor(d.Device)
		names, err := mtls.ServerNames(f)
		if err != nil {
			return fmt.Errorf("%s: %w", flag, err)
		}
		if err := o.issueDevice(d, ours, oursPEM, names); err != nil {
			return err
		}
		if d.Kind == devicemodel.CertCompact {
			// Cannot fail: issueDevice read or made it a moment ago.
			cas = append(cas, must.Value(existing(o.deviceDir(d), fileDeviceCA)))
		}
	}
	return o.share(o.apiDir, fileDeviceCAs, strings.Join(cas, "\n"))
}

func (o initOptions) issueDevice(d devicemodel.DeviceCertificate, ours *mtls.CA, oursPEM string, names []string) error {
	dir := o.deviceDir(d)
	caPEM, anchorKey, madeCA := oursPEM, "", false
	if d.Anchored() {
		var err error
		if caPEM, anchorKey, madeCA, err = o.deviceAnchor(d); err != nil {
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

	var written bool
	var left []string
	if d.Kind == devicemodel.CertPinned {
		written, err = o.sharePair(dir, caPEM, anchorKey)
	} else {
		written, left, err = o.issueServer(d, ours, caPEM, anchorKey, names)
	}
	if err != nil {
		return err
	}
	changed = changed || written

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

// sharePair puts a pinned certificate and its key where the other devices have their server
// certificate.
func (o initOptions) sharePair(dir, cert, key string) (changed bool, err error) {
	for _, f := range [][2]string{{fileProxyKey, strings.TrimSpace(key) + "\n"}, {fileProxyCert, cert}} {
		written, err := o.shareExact(dir, f[0], f[1])
		if err != nil {
			return false, err
		}
		changed = changed || written
	}
	return changed, nil
}

// issueServer issues the server certificate of a device that trusts a CA, the model's own or ours,
// unless the one there is still good. It returns the names that had no room in it.
func (o initOptions) issueServer(d devicemodel.DeviceCertificate, ours *mtls.CA, caPEM, caKey string, names []string) (changed bool, left []string, err error) {
	dir := o.deviceDir(d)
	ca, fit, algorithm := ours, names, x509.RSA
	switch d.Kind {
	case devicemodel.CertCompact:
		if ca, err = mtls.ParseCompactCA(caPEM, caKey); err != nil {
			return false, nil, fmt.Errorf("%s: %w; put it and its key back from your backup, or delete both to get a new CA for this device", filepath.Join(dir, fileDeviceCA), err)
		}
		fit, left = ca.FitCompactNames(names, o.validity)
		algorithm = x509.Ed25519
	}
	cert, err := existing(dir, fileProxyCert)
	if err != nil {
		return false, nil, err
	}
	key, err := existing(dir, fileProxyKey)
	if err != nil {
		return false, nil, err
	}
	if isFor(cert, key, algorithm) && ca.Current(cert, key, fit, o.validity/2) {
		return false, left, nil
	}
	if d.Kind == devicemodel.CertCompact {
		cert, key = ca.IssueCompactServer(fit, o.validity)
	} else {
		cert, key = ca.IssueRSAServer(fit, "DexaFix "+d.Device, o.validity)
	}
	for _, f := range [][2]string{{fileProxyKey, key}, {fileProxyCert, cert}} {
		if err := o.writeAtomic(dir, f[0], f[1], 0o400, true); err != nil {
			return false, nil, err
		}
	}
	return true, left, nil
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

// deviceAnchor returns the certificate a device would trust in place of the one in its firmware, and
// its key: the model's compact CA, or the pinned server certificate. It makes them when there are
// none. What exists is never replaced: it may be in a device's firmware.
func (o initOptions) deviceAnchor(d devicemodel.DeviceCertificate) (cert, key string, made bool, err error) {
	dir, keyDir, keyName := o.deviceDir(d), filepath.Join(o.hostDir, dirDeviceCAKeys), d.Folder()+".pem"
	certPath, keyPath := filepath.Join(dir, fileDeviceCA), filepath.Join(keyDir, keyName)
	if cert, err = existing(dir, fileDeviceCA); err != nil {
		return "", "", false, err
	}
	if key, err = existing(keyDir, keyName); err != nil {
		return "", "", false, err
	}
	if cert == "" && key == "" {
		if d.Kind == devicemodel.CertPinned {
			cert, key = mtls.NewPinnedServer(d.CommonName)
		} else {
			cert, key = mtls.NewCompactCA(d.CommonName)
		}
		if err := o.writeAtomic(keyDir, keyName, key, 0o400, true); err != nil {
			return "", "", false, err
		}
		return cert, key, true, nil
	}
	if cert == "" || key == "" {
		return "", "", false, fmt.Errorf("only one of %s and %s is there: put the other back from your backup, or delete both to get a new one for this device", certPath, keyPath)
	}
	if _, err := tls.X509KeyPair([]byte(cert), []byte(key)); err != nil {
		return "", "", false, fmt.Errorf("%s and %s: %w; put them back from your backup, or delete both to get a new one for this device", certPath, keyPath, err)
	}
	return cert, key, false, nil
}
