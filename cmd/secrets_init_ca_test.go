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
	o.webNames, o.yowNames = []string{"dexa.example.com"}, []string{"yow.example.com"}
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
	for _, c := range []struct{ cert, key, name string }{{fileWebTLSCert, fileWebTLSKey, "dexa.example.com"}, {fileYowTLSCert, fileYowTLSKey, "yow.example.com"}} {
		for _, n := range []string{c.name, "localhost", "127.0.0.1"} {
			if _, err := initLeaf(t, d["api"], c.cert, c.key).Verify(x509.VerifyOptions{Roots: pool, DNSName: n}); err != nil {
				t.Errorf("%s for %s: %v", c.cert, n, err)
			}
		}
		if got := mode(t, d["api"], c.key); got != 0o400 {
			t.Errorf("%s has mode %o", c.key, got)
		}
	}

	files := map[string]string{"host": fileCACert, "web": fileWebTLSCert, "yow": fileYowTLSCert}
	now := func() map[string]string {
		return map[string]string{"host": readFile(t, d["host"], fileCACert) + readFile(t, d["host"], fileCAKey),
			"web": readFile(t, d["api"], fileWebTLSCert), "yow": readFile(t, d["api"], fileYowTLSCert)}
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
	if got := changed(); !slices.Equal(got, []string{fileWebTLSCert, fileYowTLSCert}) {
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
	o, _ := testInit(t)
	o.yowNames = []string{"https://yow.example.com"}
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "--yow-name") {
		t.Errorf("%v", err)
	}
}

// A reverse proxy that ends TLS itself mounts the copies in the host directory, so they have to follow
// what the server presents, and nothing else may be beside them.
func TestSecretsInitCopiesTheCertificatesForAReverseProxy(t *testing.T) {
	o, d := testInit(t)
	o.webNames, o.yowNames = []string{"dexa.example.com"}, []string{"yow.example.com"}
	pairs := []struct{ dir, cert, key string }{
		{filepath.Join(d["host"], "proxy", "web"), fileWebTLSCert, fileWebTLSKey},
		{filepath.Join(d["host"], "proxy", "yow"), fileYowTLSCert, fileYowTLSKey},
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

func TestSecretsInitSaysWhenACopyForTheProxyCannotBeMade(t *testing.T) {
	o, d := testInit(t)
	if err := o.run(); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(d["host"], "proxy", "yow", "privkey.pem")
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(key, 0o700); err != nil { // a folder where the file has to be
		t.Fatal(err)
	}
	if err := o.run(); err == nil || !strings.Contains(err.Error(), "privkey.pem") {
		t.Errorf("%v", err)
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
