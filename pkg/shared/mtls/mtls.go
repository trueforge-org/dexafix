// Package mtls secures the link between the web (frontend) and api (backend) processes with mutual
// TLS: the backend only talks to a client that presents a certificate from the configured CA, and
// the frontend only talks to a backend that presents one. It sits next to the shared service secret,
// which stays required, so that either one failing does not open the link.
//
// Certificates are read from files and picked up again when the files change, so rotating one needs
// no restart. The package uses only the standard library.
package mtls

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
)

// Bundle is a CA with a certificate for the backend (server) and one for the frontend (client), in
// PEM. The CA's private key is not kept: nothing else is meant to be issued from it.
type Bundle struct {
	CA         string
	ServerCert string
	ServerKey  string
	ClientCert string
	ClientKey  string
	// Roles holds a client certificate per role, from GenerateRoles; a certificate carries its role
	// in its organizational unit (see ClientRole).
	Roles map[string]ClientPair
}

// ClientPair is a client certificate and its key.
type ClientPair struct{ Cert, Key string }

// Role names of the clients of the api process.
const (
	RoleWeb    = "web"
	RoleWorker = "worker"
	RoleYow    = "yow" // the YOW gateway (serve yow)
)

// ClientRole is the role the client certificate of a TLS request names, or "" when it names none (a
// certificate made without roles, or a connection that is not TLS). A role in a certificate lets the
// api process keep the doors apart even though both clients hold a certificate of the same CA: the
// web process's certificate does not open the worker endpoints, and a worker's does not open the
// web process's. Each door of the api process accepts its own role only (or none, for an older set).
func ClientRole(r *http.Request) string {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	if ou := r.TLS.PeerCertificates[0].Subject.OrganizationalUnit; len(ou) > 0 {
		return ou[0]
	}
	return ""
}

const (
	caValidity   = 10 * 365 * 24 * time.Hour
	leafValidity = 2 * 365 * 24 * time.Hour
)

// Generate makes a bundle. serverNames are the names and addresses the frontend uses to reach the
// backend (host names and IP addresses, such as "api" or "10.0.0.5"); "localhost" is always added.
func Generate(serverNames []string) (Bundle, error) {
	return GenerateFor(serverNames, "DexaFix api", "DexaFix web")
}

// GenerateFor is Generate for any link between two processes: serverCN and clientCN only label the
// two certificates (nothing checks them; the CA and the server names are what is verified). Every
// link should have a CA of its own, so that a certificate of one link opens nothing of another.
func GenerateFor(serverNames []string, serverCN, clientCN string) (Bundle, error) {
	return GenerateValid(serverNames, serverCN, clientCN, leafValidity)
}

// GenerateValid is GenerateFor with the validity of the two certificates (the CA's is always ten
// years: its key is thrown away, so it cannot issue anything else). A deployment that makes a new
// set at every start can use a short one.
func GenerateValid(serverNames []string, serverCN, clientCN string, validity time.Duration) (Bundle, error) {
	return generate(serverNames, serverCN, []clientSpec{{cn: clientCN}}, validity)
}

// GenerateRoles is GenerateValid with a client certificate for each of the roles (RoleWeb,
// RoleWorker and RoleYow): same CA, one certificate and key each, the role in the certificate. ClientCert is the
// web one.
func GenerateRoles(serverNames []string, serverCN string, validity time.Duration) (Bundle, error) {
	return generate(serverNames, serverCN, []clientSpec{{cn: "DexaFix web", role: RoleWeb}, {cn: "DexaFix worker", role: RoleWorker}, {cn: "DexaFix yow", role: RoleYow}}, validity)
}

type clientSpec struct{ cn, role string }

func generate(serverNames []string, serverCN string, clients []clientSpec, validity time.Duration) (Bundle, error) {
	if validity <= 0 {
		return Bundle{}, errors.New("the certificate validity must be positive")
	}
	now := time.Now().Add(-5 * time.Minute) // tolerate small clock differences between hosts
	caKey := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	caTmpl := &x509.Certificate{
		SerialNumber:          serial(),
		Subject:               pkix.Name{CommonName: "DexaFix internal CA"},
		NotBefore:             now,
		NotAfter:              now.Add(caValidity),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	caDER := must.Value(x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey))
	ca := must.Value(x509.ParseCertificate(caDER))

	var b Bundle
	b.CA = pemCert(caDER)

	srvTmpl := &x509.Certificate{
		SerialNumber: serial(),
		Subject:      pkix.Name{CommonName: serverCN},
		NotBefore:    now,
		NotAfter:     now.Add(validity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	seen := map[string]bool{}
	for _, n := range append([]string{"localhost"}, serverNames...) {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		if ip := net.ParseIP(n); ip != nil {
			srvTmpl.IPAddresses = append(srvTmpl.IPAddresses, ip)
		} else {
			srvTmpl.DNSNames = append(srvTmpl.DNSNames, n)
		}
	}
	srvTmpl.IPAddresses = append(srvTmpl.IPAddresses, net.IPv4(127, 0, 0, 1), net.IPv6loopback)
	b.ServerCert, b.ServerKey = issue(srvTmpl, ca, caKey)

	for i, c := range clients {
		subject := pkix.Name{CommonName: c.cn}
		if c.role != "" {
			subject.OrganizationalUnit = []string{c.role}
		}
		cliTmpl := &x509.Certificate{
			SerialNumber: serial(),
			Subject:      subject,
			NotBefore:    now,
			NotAfter:     now.Add(validity),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		}
		cert, key := issue(cliTmpl, ca, caKey)
		if i == 0 {
			b.ClientCert, b.ClientKey = cert, key
		}
		if c.role != "" {
			if b.Roles == nil {
				b.Roles = map[string]ClientPair{}
			}
			b.Roles[c.role] = ClientPair{Cert: cert, Key: key}
		}
	}
	return b, nil
}

func serial() *big.Int {
	return must.Value(rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127)))
}

func pemCert(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// issue makes a key and a certificate for it signed by the CA. The templates are built in this
// file, so none of the steps can fail.
func issue(tmpl *x509.Certificate, ca *x509.Certificate, caKey crypto.Signer) (certPEM, keyPEM string) {
	return issueFor(must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader)), tmpl, ca, caKey)
}

// issueFor is issue with a key that the caller made.
func issueFor(key crypto.Signer, tmpl *x509.Certificate, ca *x509.Certificate, caKey crypto.Signer) (certPEM, keyPEM string) {
	der := must.Value(x509.CreateCertificate(rand.Reader, tmpl, ca, key.Public(), caKey))
	return pemCert(der), pemKey(key)
}

func pemKey(key crypto.Signer) string {
	der := must.Value(x509.MarshalPKCS8PrivateKey(key))
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// ---- reading files, and again when they change ----

// recheck is how often the files are looked at for changes. Tests shorten it.
var recheck = 30 * time.Second

type fileState struct {
	mod  time.Time
	size int64
}

func stat(paths ...string) ([]fileState, error) {
	out := make([]fileState, len(paths))
	for i, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		out[i] = fileState{fi.ModTime(), fi.Size()}
	}
	return out, nil
}

// loader holds a value built from files and rebuilds it when the files change. A failed rebuild
// keeps the value in use: a half-written file during rotation must not break the link.
type loader[T any] struct {
	paths []string
	build func() (T, error)

	mu      sync.Mutex
	value   T
	state   []fileState
	checked time.Time
}

func newLoader[T any](build func() (T, error), paths ...string) (*loader[T], error) {
	l := &loader[T]{paths: paths, build: build}
	st, err := stat(paths...)
	if err != nil {
		return nil, err
	}
	if l.value, err = build(); err != nil {
		return nil, err
	}
	l.state, l.checked = st, time.Now()
	return l, nil
}

func (l *loader[T]) get() T {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.checked) < recheck {
		return l.value
	}
	l.checked = time.Now()
	st, err := stat(l.paths...)
	if err != nil || slices.Equal(st, l.state) {
		return l.value
	}
	if v, err := l.build(); err == nil {
		l.value, l.state = v, st
	}
	return l.value
}

func loadPair(certFile, keyFile string) func() (*tls.Certificate, error) {
	return func() (*tls.Certificate, error) {
		c, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("certificate %s with key %s: %w", certFile, keyFile, err)
		}
		return &c, nil
	}
}

func loadPool(caFile string) func() (*x509.CertPool, error) {
	return func() (*x509.CertPool, error) {
		b, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(b) {
			return nil, fmt.Errorf("%s holds no certificate", caFile)
		}
		return pool, nil
	}
}

// ServerConfig is the TLS configuration of the backend's internal listener: it presents certFile
// and only accepts clients whose certificate was issued by a CA in clientCAFile.
func ServerConfig(certFile, keyFile, clientCAFile string) (*tls.Config, error) {
	if certFile == "" || keyFile == "" || clientCAFile == "" {
		return nil, errors.New("mutual TLS needs a certificate, its key and the CA of the clients")
	}
	cert, err := newLoader(loadPair(certFile, keyFile), certFile, keyFile)
	if err != nil {
		return nil, err
	}
	pool, err := newLoader(loadPool(clientCAFile), clientCAFile)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:     tls.VersionTLS13,
		ClientAuth:     tls.RequireAndVerifyClientCert,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return cert.get(), nil },
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			return &tls.Config{
				MinVersion:     tls.VersionTLS13,
				ClientAuth:     tls.RequireAndVerifyClientCert,
				ClientCAs:      pool.get(),
				GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return cert.get(), nil },
			}, nil
		},
	}, nil
}

// ClientConfig is the TLS configuration of the frontend's calls: it only trusts a backend with a
// certificate from the CA in caFile, and presents certFile as its own. serverName, if not empty, is
// the name the backend's certificate must carry (otherwise the host of the URL).
func ClientConfig(caFile, certFile, keyFile, serverName string) (*tls.Config, error) {
	if caFile == "" || certFile == "" || keyFile == "" {
		return nil, errors.New("mutual TLS needs the CA of the backend, a client certificate and its key")
	}
	cert, err := newLoader(loadPair(certFile, keyFile), certFile, keyFile)
	if err != nil {
		return nil, err
	}
	pool, err := newLoader(loadPool(caFile), caFile)
	if err != nil {
		return nil, err
	}
	// RootCAs is a pool fixed at creation, so the verification is done by hand against the pool in
	// force, which lets a rotated CA take effect without a restart.
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		ServerName:         serverName,
		InsecureSkipVerify: true, // replaced by VerifyConnection below, which checks everything
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			return cert.get(), nil
		},
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the backend presented no certificate")
			}
			// The name that was asked for, not cs.ServerName: for an IP address Go sends no SNI and
			// leaves the state's name empty, which would skip the check of the certificate's addresses.
			name := serverName
			if name == "" {
				name = cs.ServerName
			}
			opts := x509.VerifyOptions{
				Roots:         pool.get(),
				DNSName:       name,
				Intermediates: x509.NewCertPool(),
				KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			}
			for _, c := range cs.PeerCertificates[1:] {
				opts.Intermediates.AddCert(c)
			}
			_, err := cs.PeerCertificates[0].Verify(opts)
			return err
		},
	}, nil
}
