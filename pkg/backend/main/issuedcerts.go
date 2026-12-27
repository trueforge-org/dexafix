package mainbackend

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"sync"

	"github.com/rs/zerolog/log"

	"github.com/trueforge-org/dexafix/pkg/shared/tlsutil"
)

// IssuedCertificates names the files `dexafix secrets init` issues from the deployment's own CA: a
// certificate for browsers, one for YOW scales, and the CA's certificate, which is only shown. The
// CA's private key is never given to this process. An empty name leaves that part out.
type IssuedCertificates struct{ WebCert, WebKey, YowCert, YowKey, CA string }

// WithIssuedCertificates makes them the default certificates of the Admin page: the one for browsers
// instead of one this backend would generate, the one for scales while no other is chosen. The files are read again while the backend runs
// (StartSettingsPoll). A file that is missing or damaged is logged and is not fatal.
func WithIssuedCertificates(f IssuedCertificates) Option {
	return func(s *Backend) {
		s.issued.files = f
		s.issued.refresh()
	}
}

// issuedPair is a certificate that was read and checked. Its zero value is none.
type issuedPair struct {
	certPEM, keyPEM string
	cert            *tls.Certificate
	info            *tlsutil.Info
}

type issuedCerts struct {
	files IssuedCertificates // set before the backend is used

	mu       sync.Mutex
	web, yow issuedPair
	ca       string            // PEM, certificates only
	warned   map[string]string // the last problem logged for each file, so that the poll does not repeat it
}

// hasWeb reports whether secrets init issues the certificate for browsers here.
func (c *issuedCerts) hasWeb() bool { return c.files.WebCert != "" }

func (c *issuedCerts) get() (web, yow issuedPair, ca string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.web, c.yow, c.ca
}

// refresh reads the files again and reports whether something else is in force now. What cannot be
// used, such as a new certificate whose key is still being replaced, leaves the old one in force
// and is tried again at the next call.
func (c *issuedCerts) refresh() (changed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	pair := func(certFile, keyFile string, have *issuedPair, check func(*tls.Certificate) error) {
		if certFile == "" {
			return
		}
		next, err := readPair(certFile, keyFile, *have, check)
		c.note(certFile, err)
		if err == nil && next.cert != have.cert {
			*have, changed = next, true
		}
	}
	pair(c.files.WebCert, c.files.WebKey, &c.web, func(*tls.Certificate) error { return nil })
	pair(c.files.YowCert, c.files.YowKey, &c.yow, checkYowCertificate)
	if c.files.CA != "" {
		ca, err := readCA(c.files.CA)
		c.note(c.files.CA, err)
		if err == nil && ca != c.ca {
			c.ca, changed = ca, true
		}
	}
	return changed
}

func (c *issuedCerts) note(file string, err error) {
	if err == nil {
		delete(c.warned, file)
		return
	}
	if c.warned[file] == err.Error() {
		return
	}
	if c.warned == nil {
		c.warned = map[string]string{}
	}
	c.warned[file] = err.Error()
	log.Warn().Err(err).Str("file", file).Msg("a certificate made by secrets init cannot be used")
}

// readPair returns have itself when the files did not change.
func readPair(certFile, keyFile string, have issuedPair, check func(*tls.Certificate) error) (issuedPair, error) {
	cert, err := os.ReadFile(certFile)
	if err != nil {
		return have, err
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		return have, err
	}
	if string(cert) == have.certPEM && string(key) == have.keyPEM {
		return have, nil
	}
	p := issuedPair{certPEM: string(cert), keyPEM: string(key)}
	if p.cert, p.info, err = tlsutil.Parse(p.certPEM, p.keyPEM); err != nil {
		return have, err
	}
	return p, check(p.cert)
}

// readCA returns the certificates in the file and nothing else that may be in it: what it returns is
// shown on a page.
func readCA(file string) (string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	var out []byte
	for {
		var block *pem.Block
		if block, b = pem.Decode(b); block == nil {
			break
		}
		if _, err := x509.ParseCertificate(block.Bytes); block.Type == "CERTIFICATE" && err == nil {
			out = append(out, pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: block.Bytes})...)
		}
	}
	if len(out) == 0 {
		return "", errors.New("the file holds no certificate")
	}
	return string(out), nil
}
