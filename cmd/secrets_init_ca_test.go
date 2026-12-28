package cmd

import (
	"crypto/tls"
	"crypto/x509"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/mtls"
)

func initLeaf(t *testing.T, dir, certFile, keyFile string) *x509.Certificate {
	t.Helper()
	c, err := tls.X509KeyPair([]byte(readFile(t, dir, certFile)), []byte(readFile(t, dir, keyFile)))
	if err != nil {
		t.Fatal(err)
	}
	return c.Leaf
}

func TestSecretsInitKeepsItsCAOnTheHostAndSharesOnlyCertificates(t *testing.T) {
	o, d := testInit(t)
	o.webNames, o.yowNames, o.wsm02Names = []string{"dexa.example.com"}, []string{"yow.example.com"}, []string{"wsm02.example.com"}
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if got := mode(t, d["host"], fileCAKey); got != 0o400 {
		t.Errorf("the CA's key has mode %o", got)
	}
	if left := time.Until(initLeaf(t, d["host"], fileCACert, fileCAKey).NotAfter); left < 99*365*24*time.Hour {
		t.Errorf("the CA is valid for %v", left)
	}
	caKey := readFile(t, d["host"], fileCAKey)
	for name, dir := range d {
		if err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			if path != filepath.Join(d["host"], fileCAKey) && strings.Contains(readFile(t, filepath.Dir(path), e.Name()), caKey) {
				t.Errorf("%s: %s holds the CA's private key", name, path)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(readFile(t, d["api"], fileCACert)))
	for _, c := range []struct{ cert, key, name string }{{fileWebTLSCert, fileWebTLSKey, "dexa.example.com"}, {fileYowTLSCert, fileYowTLSKey, "yow.example.com"}, {fileWsm02TLSCert, fileWsm02TLSKey, "wsm02.example.com"}} {
		for _, n := range []string{c.name, "localhost", "127.0.0.1"} {
			if _, err := initLeaf(t, d["api"], c.cert, c.key).Verify(x509.VerifyOptions{Roots: pool, DNSName: n}); err != nil {
				t.Errorf("%s for %s: %v", c.cert, n, err)
			}
		}
		if got := mode(t, d["api"], c.key); got != 0o400 {
			t.Errorf("%s has mode %o", c.key, got)
		}
	}

	files := map[string]string{"host": fileCACert, "web": fileWebTLSCert, "yow": fileYowTLSCert, "wsm02": fileWsm02TLSCert}
	now := func() map[string]string {
		return map[string]string{"host": readFile(t, d["host"], fileCACert) + readFile(t, d["host"], fileCAKey),
			"web": readFile(t, d["api"], fileWebTLSCert), "yow": readFile(t, d["api"], fileYowTLSCert), "wsm02": readFile(t, d["api"], fileWsm02TLSCert)}
	}
	// changed runs init again and says which of the files are new.
	changed := func() (out []string) {
		t.Helper()
		before := now()
		if err := o.run(); err != nil {
			t.Fatal(err)
		}
		for k, v := range now() {
			if v != before[k] {
				out = append(out, files[k])
			}
		}
		slices.Sort(out)
		return out
	}
	if got := changed(); len(got) != 0 {
		t.Errorf("a second run replaced %v", got)
	}
	o.webNames = append(o.webNames, "10.0.0.5")
	if got := changed(); !slices.Equal(got, []string{fileWebTLSCert}) {
		t.Errorf("another name for web replaced %v", got)
	}
	o.validity *= 3 // the certificates now have less than half of it left
	if got := changed(); !slices.Equal(got, []string{fileWebTLSCert, fileWsm02TLSCert, fileYowTLSCert}) {
		t.Errorf("certificates near their end: replaced %v", got)
	}
	// The volumes are gone (docker compose down -v): the same CA issues new certificates.
	if err := os.RemoveAll(d["api"]); err != nil {
		t.Fatal(err)
	}
	ca := readFile(t, d["host"], fileCACert)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, d["host"], fileCACert) != ca || readFile(t, d["api"], fileCACert) != ca {
		t.Error("losing the volumes changed the CA")
	}
	// An administrator who wants another CA deletes both files.
	for _, n := range []string{fileCACert, fileCAKey} {
		if err := os.Remove(filepath.Join(d["host"], n)); err != nil {
			t.Fatal(err)
		}
	}
	oldWeb := readFile(t, d["api"], fileWebTLSCert)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, d["api"], fileCACert) == ca || readFile(t, d["api"], fileWebTLSCert) == oldWeb {
		t.Error("a new CA did not issue the certificates again")
	}
}

func TestSecretsInitNeverReplacesHalfACA(t *testing.T) {
	for _, missing := range []string{fileCACert, fileCAKey} {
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
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	_, otherKey := mtls.NewCA()
	replaceFile(t, filepath.Join(d["host"], fileCAKey), otherKey, 0o400)
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "do not belong together") || strings.Contains(err.Error(), "BEGIN") {
		t.Errorf("a key of another CA: %v", err)
	}
}

func TestSecretsInitRefusesACertificateNameThatIsNotOne(t *testing.T) {
	for _, c := range []struct {
		flag string
		set  func(*initOptions, []string)
	}{
		{"--yow-name", func(o *initOptions, n []string) { o.yowNames = n }},
		{"--wsm02-name", func(o *initOptions, n []string) { o.wsm02Names = n }},
	} {
		o, _ := testInit(t)
		c.set(&o, []string{"https://example.com"})
		if err := o.run(); err == nil || !strings.Contains(err.Error(), c.flag) {
			t.Errorf("%s: %v", c.flag, err)
		}
	}
}

// A reverse proxy that ends TLS itself mounts the copies in the host directory, so they have to follow
// what the server presents, and nothing else may be beside them.
func TestSecretsInitCopiesTheCertificatesForAReverseProxy(t *testing.T) {
	o, d := testInit(t)
	o.webNames, o.yowNames, o.wsm02Names = []string{"dexa.example.com"}, []string{"yow.example.com"}, []string{"wsm02.example.com"}
	pairs := []struct{ dir, cert, key string }{
		{filepath.Join(d["host"], "proxy", "web"), fileWebTLSCert, fileWebTLSKey},
		{filepath.Join(d["host"], "proxy", "yow"), fileYowTLSCert, fileYowTLSKey},
		{filepath.Join(d["host"], "proxy", "wsm02"), fileWsm02TLSCert, fileWsm02TLSKey},
	}
	// check runs init and compares the copies with the api directory.
	check := func(when string) {
		t.Helper()
		if err := o.run(); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		for _, p := range pairs {
			initLeaf(t, p.dir, "fullchain.pem", "privkey.pem") // the two belong together
			if readFile(t, p.dir, "fullchain.pem") != readFile(t, d["api"], p.cert) || readFile(t, p.dir, "privkey.pem") != readFile(t, d["api"], p.key) {
				t.Errorf("%s: %s is not the pair of the api directory", when, p.dir)
			}
			if got := mode(t, p.dir, "privkey.pem"); got != 0o400 {
				t.Errorf("%s: the key in %s has mode %o", when, p.dir, got)
			}
			if entries, _ := os.ReadDir(p.dir); len(entries) != 2 {
				t.Errorf("%s: %s holds %v", when, p.dir, entries)
			}
		}
	}
	stat := func() (out []os.FileInfo) {
		for _, p := range pairs {
			fi, err := os.Stat(filepath.Join(p.dir, "fullchain.pem"))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fi)
		}
		return out
	}
	check("the first run")
	first := stat()
	check("a second run")
	second := stat()
	for i := range pairs {
		if !os.SameFile(first[i], second[i]) {
			t.Errorf("a run without a new certificate replaced the copy in %s", pairs[i].dir)
		}
	}

	// A deployment of before this feature has certificates and no copies.
	if err := os.RemoveAll(filepath.Join(d["host"], "proxy")); err != nil {
		t.Fatal(err)
	}
	check("without the copies")

	old := readFile(t, pairs[0].dir, "fullchain.pem")
	o.webNames = []string{"new.example.com"}
	check("another name")
	if readFile(t, pairs[0].dir, "fullchain.pem") == old {
		t.Error("the copy did not follow the new certificate")
	}
	o.validity *= 3 // less than half of the validity is left
	check("a renewal")
}

// The Sleep mat gets a certificate of its own, from the same deployment CA. It is kept until its
// names change, and an older deployment gains it on the next run without web, yow or the CA changing.
func TestSecretsInitIssuesTheWsm02Certificate(t *testing.T) {
	o, d := testInit(t)
	o.wsm02Names = []string{"wsm02.example.com"}
	proxy := filepath.Join(d["host"], "proxy", "wsm02")
	check := func(when string) *x509.Certificate {
		t.Helper()
		leaf := initLeaf(t, d["api"], fileWsm02TLSCert, fileWsm02TLSKey)
		if leaf.Subject.CommonName != "DexaFix WSM02" {
			t.Errorf("%s: common name %q", when, leaf.Subject.CommonName)
		}
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(readFile(t, d["host"], fileCACert)))
		for _, n := range []string{"wsm02.example.com", "localhost", "127.0.0.1"} {
			if _, err := leaf.Verify(x509.VerifyOptions{Roots: pool, DNSName: n}); err != nil {
				t.Errorf("%s: certificate for %s: %v", when, n, err)
			}
		}
		if readFile(t, proxy, "fullchain.pem") != readFile(t, d["api"], fileWsm02TLSCert) ||
			readFile(t, proxy, "privkey.pem") != readFile(t, d["api"], fileWsm02TLSKey) {
			t.Errorf("%s: the proxy copy is not the pair of the api directory", when)
		}
		if entries, _ := os.ReadDir(proxy); len(entries) != 2 {
			t.Errorf("%s: the proxy folder holds %v", when, entries)
		}
		for _, f := range []struct{ dir, name string }{{proxy, "privkey.pem"}, {d["api"], fileWsm02TLSKey}} {
			if got := mode(t, f.dir, f.name); got != 0o400 {
				t.Errorf("%s: %s has mode %o", when, f.name, got)
			}
		}
		return leaf
	}
	run := func() {
		t.Helper()
		if err := o.run(); err != nil {
			t.Fatal(err)
		}
	}
	run()
	first := check("the first run")
	run()
	second := check("a second run")
	if second.SerialNumber.Cmp(first.SerialNumber) != 0 {
		t.Error("the certificate was replaced although nothing changed")
	}
	o.wsm02Names = append(o.wsm02Names, "mat.example.com")
	run()
	third := check("another name")
	if third.SerialNumber.Cmp(second.SerialNumber) == 0 {
		t.Error("a new name did not renew the certificate")
	}

	// An older deployment has web and yow and no WSM02 files yet: init adds them and keeps the rest.
	old, od := testInit(t)
	old.webNames, old.yowNames = []string{"dexa.example.com"}, []string{"yow.example.com"}
	if err := old.run(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{fileWsm02TLSCert, fileWsm02TLSKey} {
		if err := os.Remove(filepath.Join(od["api"], n)); err != nil {
			t.Fatal(err)
		}
	}
	oldProxy := filepath.Join(od["host"], "proxy", "wsm02")
	if err := os.RemoveAll(oldProxy); err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{
		"ca_cert": readFile(t, od["host"], fileCACert), "ca_key": readFile(t, od["host"], fileCAKey),
		"web cert": readFile(t, od["api"], fileWebTLSCert), "web key": readFile(t, od["api"], fileWebTLSKey),
		"yow cert": readFile(t, od["api"], fileYowTLSCert), "yow key": readFile(t, od["api"], fileYowTLSKey),
	}
	old.wsm02Names = []string{"wsm02.example.com"}
	if err := old.run(); err != nil {
		t.Fatal(err)
	}
	added := map[string]string{
		"ca_cert": readFile(t, od["host"], fileCACert), "ca_key": readFile(t, od["host"], fileCAKey),
		"web cert": readFile(t, od["api"], fileWebTLSCert), "web key": readFile(t, od["api"], fileWebTLSKey),
		"yow cert": readFile(t, od["api"], fileYowTLSCert), "yow key": readFile(t, od["api"], fileYowTLSKey),
	}
	for k, v := range kept {
		if added[k] != v {
			t.Errorf("the upgrade changed %s", k)
		}
	}
	initLeaf(t, od["api"], fileWsm02TLSCert, fileWsm02TLSKey)
	initLeaf(t, oldProxy, "fullchain.pem", "privkey.pem")
	if readFile(t, oldProxy, "fullchain.pem") != readFile(t, od["api"], fileWsm02TLSCert) {
		t.Error("the upgrade did not copy the new certificate for the proxy")
	}
}

// The command line takes --wsm02-name, and a bad one names the flag.
func TestSecretsInitCommandTakesAWsm02Name(t *testing.T) {
	root := t.TempDir()
	dir := func(n string) string { return filepath.Join(root, n) }
	args := []string{"secrets", "init", "--host-dir", dir("host"), "--api-dir", dir("api"), "--wsm02-name", "wsm02.example.com", "--mtls-days", "30"}
	if _, _, err := run(t, args...); err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM([]byte(readFile(t, dir("host"), fileCACert)))
	if _, err := initLeaf(t, dir("api"), fileWsm02TLSCert, fileWsm02TLSKey).Verify(x509.VerifyOptions{Roots: pool, DNSName: "wsm02.example.com"}); err != nil {
		t.Errorf("the command line name: %v", err)
	}
	initLeaf(t, filepath.Join(dir("host"), "proxy", "wsm02"), "fullchain.pem", "privkey.pem")
	if _, _, err := run(t, append(args[:len(args)-2], "--wsm02-name", "https://wsm02.example.com")...); err == nil || !strings.Contains(err.Error(), "--wsm02-name") {
		t.Errorf("a bad --wsm02-name: %v", err)
	}
}

// Without the api directory there are no certificates, and no empty folders that suggest them.
func TestSecretsInitMakesNoProxyFolderWithoutCertificates(t *testing.T) {
	o, d := testInit(t)
	if err := (initOptions{hostDir: d["host"], validity: o.validity, uid: -1, gid: -1}).run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d["host"], "proxy")); !os.IsNotExist(err) {
		t.Errorf("proxy: %v", err)
	}
}
