package cmd

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// deviceFiles reads every file of the devices and their CA keys, by path below the host directory.
func deviceFiles(t *testing.T, host string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, top := range []string{dirDevices, dirDeviceCAKeys} {
		if err := filepath.WalkDir(filepath.Join(host, top), func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			out[strings.TrimPrefix(path, host+"/")] = string(b)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func changedFiles(before, after map[string]string) (out []string) {
	for name, v := range after {
		if before[name] != v {
			out = append(out, name)
		}
	}
	return out
}

func TestSecretsInitMakesACertificateForEveryDevice(t *testing.T) {
	o, d := testInit(t)
	o.yowNames = []string{"yow.example.com"}
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	algorithms := map[devicemodel.CertificateKind]x509.PublicKeyAlgorithm{
		devicemodel.CertCompact: x509.Ed25519, devicemodel.CertRSA: x509.RSA,
		devicemodel.CertPinned: x509.RSA,
	}
	files := deviceFiles(t, d["host"])
	ours := readFile(t, d["host"], fileCACert)
	for _, dev := range devicemodel.DeviceCertificates() {
		dir := filepath.Join(d["host"], dirDevices, dev.Folder())
		leaf := initLeaf(t, dir, fileProxyCert, fileProxyKey)
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(readFile(t, dir, fileDeviceCA)))
		name := "yow.example.com"
		if dev.Kind == devicemodel.CertPinned {
			name = "" // as the stock one, it names its host in the subject only
			if leaf.Subject.CommonName != dev.CommonName || string(leaf.Raw) != files[filepath.Join(dirDevices, dev.Folder(), fileDeviceCADER)] {
				t.Errorf("%s: %s is not the certificate that is pinned", dev.Device, leaf.Subject)
			}
		}
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: name}); err != nil {
			t.Errorf("%s: %v", dev.Device, err)
		}
		if leaf.PublicKeyAlgorithm != algorithms[dev.Kind] {
			t.Errorf("%s has a %v key", dev.Device, leaf.PublicKeyAlgorithm)
		}
		if isOurs := readFile(t, dir, fileDeviceCA) == ours; isOurs == dev.Anchored() {
			t.Errorf("%s (%s): the CA is ours: %v", dev.Device, dev.Kind, isOurs)
		}
		for _, n := range []string{fileDeviceCA, fileDeviceCADER, fileDeviceCAPub, fileProxyCert, fileProxyKey} {
			if got := mode(t, dir, n); got != 0o400 {
				t.Errorf("%s/%s has mode %o", dev.Device, n, got)
			}
		}
		der := files[filepath.Join(dirDevices, dev.Folder(), fileDeviceCADER)]
		if c, err := x509.ParseCertificate([]byte(der)); err != nil || !c.IsCA {
			t.Errorf("%s: ca.der: %v", dev.Device, err)
		}
		_, err := os.Stat(filepath.Join(d["host"], dirDeviceCAKeys, dev.Folder()+".pem"))
		if (err == nil) != dev.Anchored() {
			t.Errorf("%s (%s): its CA key: %v", dev.Device, dev.Kind, err)
		}
	}
	// No CA key leaves its folder, and nothing of the devices reaches a process.
	pinned := map[string]bool{}
	for _, dev := range devicemodel.DeviceCertificates() {
		pinned[dev.Folder()] = dev.Kind == devicemodel.CertPinned
	}
	for name, v := range files {
		if key, ok := strings.CutPrefix(name, dirDeviceCAKeys+"/"); ok {
			for _, dir := range d {
				_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
					// A pinned certificate is the server certificate too: its key is also the server's.
					served := filepath.Join(d["host"], dirDevices, strings.TrimSuffix(key, ".pem"), fileProxyKey)
					if path == served && pinned[strings.TrimSuffix(key, ".pem")] {
						return nil
					}
					if err == nil && !e.IsDir() && path != filepath.Join(d["host"], dirDeviceCAKeys, key) {
						if b, _ := os.ReadFile(path); strings.Contains(string(b), strings.TrimSpace(v)) {
							t.Errorf("%s holds the key %s", path, key)
						}
					}
					return nil
				})
			}
		}
	}
	for n, dir := range d {
		if _, err := os.Stat(filepath.Join(dir, dirDevices)); n != "host" && err == nil {
			t.Errorf("%s got the devices' certificates", n)
		}
	}

	var log bytes.Buffer
	o.log = &log
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if got := changedFiles(files, deviceFiles(t, d["host"])); len(got) != 0 {
		t.Errorf("a second run changed %v", got)
	}
	if !strings.Contains(log.String(), "kept      "+filepath.Join(d["host"], dirDevices, "wbs13")) {
		t.Errorf("the second run did not say it kept the certificates:\n%s", log.String())
	}

	// Another name: new server certificates, the same CAs.
	o.yowNames = append(o.yowNames, "192.0.2.10")
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	got := changedFiles(files, deviceFiles(t, d["host"]))
	issued := 0
	for _, dev := range devicemodel.DeviceCertificates() {
		if dev.Kind != devicemodel.CertPinned { // a pinned one is in firmware: names do not renew it
			issued++
		}
	}
	if len(got) != 2*issued {
		t.Errorf("another name changed %d files", len(got))
	}
	for _, name := range got {
		if base := filepath.Base(name); base != fileProxyCert && base != fileProxyKey {
			t.Errorf("another name changed %s", name)
		}
	}
}

func TestSecretsInitWBS08Ed25519CertificateCompletesVerifiedTLS13Handshake(t *testing.T) {
	o, d := testInit(t)
	o.yowNames = []string{"yow.example.com"}
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(d["host"], dirDevices, "wbs08")
	pair, err := tls.X509KeyPair([]byte(readFile(t, dir, fileProxyCert)), []byte(readFile(t, dir, fileProxyKey)))
	if err != nil {
		t.Fatal(err)
	}
	if pair.Leaf.PublicKeyAlgorithm != x509.Ed25519 {
		t.Fatalf("WBS08 certificate has a %v key, want Ed25519", pair.Leaf.PublicKeyAlgorithm)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(readFile(t, dir, fileDeviceCA))) {
		t.Fatal("the generated WBS08 CA is not a certificate")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsLn := tls.NewListener(ln, &tls.Config{
		Certificates: []tls.Certificate{pair},
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
	})
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("ok"))
		}),
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() { _ = srv.Serve(tlsLn) }()
	t.Cleanup(func() { _ = srv.Close() })

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs:    pool,
		ServerName: "yow.example.com",
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
	}}}
	resp, err := client.Get("https://" + ln.Addr().String() + "/cgi-bin/once")
	if err != nil {
		t.Fatalf("verified loopback handshake: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("got status %d and body %q", resp.StatusCode, body)
	}
	if resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 || !resp.TLS.HandshakeComplete || len(resp.TLS.VerifiedChains) == 0 {
		t.Fatalf("verified TLS 1.3 state missing: %+v", resp.TLS)
	}

	for name, roots := range map[string]*x509.CertPool{
		"another name": func() *x509.CertPool {
			p := x509.NewCertPool()
			p.AppendCertsFromPEM([]byte(readFile(t, dir, fileDeviceCA)))
			return p
		}(),
		"deployment CA": func() *x509.CertPool {
			p := x509.NewCertPool()
			p.AppendCertsFromPEM([]byte(readFile(t, d["host"], fileCACert)))
			return p
		}(),
	} {
		serverName := "yow.example.com"
		if name == "another name" {
			serverName = "other.example.com"
		}
		bad := &tls.Config{RootCAs: roots, ServerName: serverName, MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13}
		conn, err := tls.DialWithDialer(&net.Dialer{}, "tcp", ln.Addr().String(), bad)
		if err == nil {
			_ = conn.Close()
			t.Errorf("%s verified the WBS08 certificate", name)
		}
	}
}

func TestSecretsInitSaysWhichNamesADeviceCertificateHasNoRoomFor(t *testing.T) {
	o, _ := testInit(t)
	for _, c := range []string{"a", "b", "c", "d"} {
		o.yowNames = append(o.yowNames, strings.Repeat(c, 60)+".example.com")
	}
	var log bytes.Buffer
	o.log = &log
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "no room in the certificate for ") {
		t.Errorf("nothing about the names left out:\n%s", log.String())
	}
}

func TestSecretsInitMakesTheFilesDerivedFromADeviceCAAgain(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	before := deviceFiles(t, d["host"])
	der := filepath.Join(d["host"], dirDevices, "wbs13", fileDeviceCADER)
	if err := os.Remove(der); err != nil {
		t.Fatal(err)
	}
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if got := changedFiles(before, deviceFiles(t, d["host"])); len(got) != 0 {
		t.Errorf("changed %v", got)
	}
}

func TestSecretsInitNeverReplacesHalfADeviceCA(t *testing.T) {
	for _, missing := range []string{filepath.Join(dirDevices, "wbs13", fileDeviceCA), filepath.Join(dirDeviceCAKeys, "wbs13.pem")} {
		o, d := testInit(t)
		if err := o.run(); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(d["host"], missing)); err != nil {
			t.Fatal(err)
		}
		if err := o.run(); err == nil || !strings.Contains(err.Error(), "only one of") {
			t.Errorf("without %s: %v", missing, err)
		}
		if _, err := os.Stat(filepath.Join(d["host"], missing)); !os.IsNotExist(err) {
			t.Errorf("%s was made again", missing)
		}
	}
}

func TestSecretsInitStopsAtADamagedDeviceCA(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	replaceFile(t, filepath.Join(d["host"], dirDevices, "wbs13", fileDeviceCA), "damaged\n", 0o400)
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "from your backup") {
		t.Fatalf("%v", err)
	}
}

// A CA that cannot sign compact certificates, put where a model's own belongs.
func TestSecretsInitStopsAtADeviceCAOfTheWrongKind(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	replaceFile(t, filepath.Join(d["host"], dirDevices, "wbs13", fileDeviceCA), readFile(t, d["host"], fileCACert)+"\n", 0o400)
	replaceFile(t, filepath.Join(d["host"], dirDeviceCAKeys, "wbs13.pem"), readFile(t, d["host"], fileCAKey)+"\n", 0o400)
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "Ed25519") {
		t.Fatalf("%v", err)
	}
}

func TestIssuingDeviceCertificatesFails(t *testing.T) {
	o, _ := testInit(t)
	o.yowNames = []string{"https://yow.example.com"}
	if err := o.issueDevices(nil, ""); err == nil || !strings.Contains(err.Error(), "--yow-name") {
		t.Errorf("a name that is none: %v", err)
	}
	// Our CA's certificate is what the devices that use it get: text that is none stops init.
	dev := devicemodel.DeviceCertificate{Device: "SCT01", Kind: devicemodel.CertRSA}
	if err := o.issueDevice(dev, nil, "nothing", nil); err == nil || !strings.Contains(err.Error(), fileDeviceCA) {
		t.Errorf("a damaged CA: %v", err)
	}
}
