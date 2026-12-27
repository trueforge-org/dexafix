package tlsutil

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// CheckOptions are the limits Check holds a server to. The defaults of the command are those of a
// YOW scale: a P-256 key, a chain of a leaf and one intermediate, records of at most 4096 bytes.
type CheckOptions struct {
	MaxRecord  int           // the largest TLS record payload the server may send
	MaxChain   int           // the most certificates the server may send
	MinVersion uint16        // lowest TLS version offered (tls.VersionTLS12 when 0)
	MaxVersion uint16        // highest TLS version offered (tls.VersionTLS12 when 0)
	Timeout    time.Duration // for the whole connection (10 s when 0)
}

// CheckReport is what Check saw. Problems is empty when the server passes.
type CheckReport struct {
	Address     string
	TLSVersion  string
	CipherSuite string
	KeyType     string // "ECDSA", "RSA", "Ed25519" or the Go type
	Curve       string // the curve of an ECDSA key, the size of an RSA key, otherwise empty
	ChainLength int
	CertSizes   []int // DER size of each certificate, leaf first
	Records     []int // payload size of each record the server sent during the handshake
	MaxRecord   int
	Problems    []string
}

// recordCounter reads the TLS record headers out of the bytes a connection delivers, whatever the
// size of each read.
type recordCounter struct {
	hdr     [5]byte
	have    int // header bytes collected
	skip    int // payload bytes still to skip
	size    int // payload size of the record in progress
	records []int
}

func (r *recordCounter) feed(p []byte) {
	for len(p) > 0 {
		if r.skip > 0 {
			n := min(r.skip, len(p))
			r.skip -= n
			p = p[n:]
			continue
		}
		n := copy(r.hdr[r.have:], p)
		r.have += n
		p = p[n:]
		if r.have == len(r.hdr) {
			r.size = int(r.hdr[3])<<8 | int(r.hdr[4])
			r.records = append(r.records, r.size)
			r.skip = r.size
			r.have = 0
		}
	}
}

type recordConn struct {
	net.Conn
	rc *recordCounter
}

func (c *recordConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.rc.feed(p[:n])
	return n, err
}

// Check connects to addr (host or host:port; the port defaults to 443) the way a firmware scale
// does: it offers only the P-256 curve and a conservative ECDSA or RSA suite with AES-GCM, and it
// does not verify the certificate, because the scale does not. It returns what the server sent
// and the ways in which that breaks the limits. The error is for a connection that did not get
// through the handshake.
func Check(ctx context.Context, addr string, opt CheckOptions) (*CheckReport, error) {
	addr = strings.TrimSpace(addr)
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(strings.Trim(addr, "[]"), "443")
	}
	host, _, _ := net.SplitHostPort(addr)
	if host == "" {
		return nil, errors.New("tls-check needs a host name or address")
	}
	if opt.MinVersion == 0 {
		opt.MinVersion = tls.VersionTLS12
	}
	if opt.MaxVersion == 0 {
		opt.MaxVersion = tls.VersionTLS12
	}
	if opt.Timeout == 0 {
		opt.Timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, opt.Timeout)
	defer cancel()

	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	defer raw.Close()
	rc := &recordCounter{}
	cfg := &tls.Config{
		// The scale does not verify the certificate; this command only looks at it.
		InsecureSkipVerify: true, //nolint:gosec
		MinVersion:         opt.MinVersion,
		MaxVersion:         opt.MaxVersion,
		CurvePreferences:   []tls.CurveID{tls.CurveP256},
		CipherSuites: []uint16{
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
		},
	}
	if net.ParseIP(host) == nil {
		cfg.ServerName = host
	}
	conn := tls.Client(&recordConn{Conn: raw, rc: rc}, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	st := conn.ConnectionState()

	rep := &CheckReport{
		Address:     addr,
		TLSVersion:  tls.VersionName(st.Version),
		CipherSuite: tls.CipherSuiteName(st.CipherSuite),
		ChainLength: len(st.PeerCertificates),
		Records:     rc.records,
	}
	for _, c := range st.PeerCertificates {
		rep.CertSizes = append(rep.CertSizes, len(c.Raw))
	}
	for _, n := range rc.records {
		rep.MaxRecord = max(rep.MaxRecord, n)
	}
	leaf := st.PeerCertificates[0]
	if k, ok := leaf.PublicKey.(*ecdsa.PublicKey); ok {
		rep.KeyType = "ECDSA"
		rep.Curve = k.Curve.Params().Name
		if k.Curve != elliptic.P256() {
			rep.Problems = append(rep.Problems, "the key is ECDSA on "+rep.Curve+", not P-256")
		}
	} else {
		// With only ECDSA and RSA suites on offer this is an RSA key.
		rep.KeyType = strings.TrimPrefix(fmt.Sprintf("%T", leaf.PublicKey), "*")
		rep.Problems = append(rep.Problems, "the key is "+rep.KeyType+", not ECDSA P-256")
	}
	if opt.MaxChain > 0 && rep.ChainLength > opt.MaxChain {
		rep.Problems = append(rep.Problems, fmt.Sprintf("the chain has %d certificates, at most %d allowed", rep.ChainLength, opt.MaxChain))
	}
	if opt.MaxRecord > 0 && rep.MaxRecord > opt.MaxRecord {
		rep.Problems = append(rep.Problems, fmt.Sprintf("a handshake record is %d bytes, at most %d allowed", rep.MaxRecord, opt.MaxRecord))
	}
	return rep, nil
}
