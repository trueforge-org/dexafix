// Package x509anchor replaces one embedded X.509 trust anchor. It is an adapter for pkg/overlay.
// The firmware refers to its anchor with a pointer and a length; this package changes those and the
// certificate together. Recomputing the image container's checksums belongs to the firmware layer
// that knows that container.
package x509anchor

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"

	"github.com/trueforge-org/dexafix/pkg/overlay"
)

// Name is the adapter name used in plans.
const Name = "x509-anchor-v1"

type field struct {
	Offset int `json:"offset"`
	Width  int `json:"width"`
}

type site struct {
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	SHA256 string `json:"sha256"`
}

type relocation struct {
	Offset         int    `json:"offset"`
	Capacity       int    `json:"capacity"`
	ExpectedSHA256 string `json:"expectedSha256"`
}

type config struct {
	Pointer        field       `json:"pointer"`
	PointerBase    uint64      `json:"pointerBase"`
	Length         field       `json:"length"`
	Certificate    site        `json:"certificate"`
	Relocate       *relocation `json:"relocate"`
	Algorithm      string      `json:"algorithm"`
	MaxCertificate int         `json:"maxCertificateLength"`
}

type anchor struct {
	plan   overlay.Plan
	cfg    config
	der    []byte
	at     int
	length int
}

func decodePlan(plan overlay.Plan) (config, error) {
	var cfg config
	if plan.Adapter != Name {
		return cfg, fmt.Errorf("plan uses adapter %q", plan.Adapter)
	}
	d := json.NewDecoder(bytes.NewReader(plan.Config))
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("invalid config: %w", err)
	}
	if _, err := d.Token(); err != io.EOF {
		return cfg, errors.New("invalid config: data after the JSON object")
	}
	switch {
	case cfg.Algorithm != "Ed25519":
		return cfg, fmt.Errorf("unsupported anchor algorithm %q", cfg.Algorithm)
	case cfg.MaxCertificate <= 0 || cfg.MaxCertificate > 1<<20:
		return cfg, errors.New("invalid maximum certificate length")
	case cfg.Pointer.Offset < 0 || cfg.Length.Offset < 0 || cfg.Certificate.Offset < 0 || cfg.Certificate.Length <= 0:
		return cfg, errors.New("negative or empty site")
	case cfg.Pointer.Width != 2 && cfg.Pointer.Width != 4, cfg.Length.Width != 2 && cfg.Length.Width != 4:
		return cfg, errors.New("pointer and length widths must be 2 or 4")
	case !hash(cfg.Certificate.SHA256):
		return cfg, errors.New("invalid certificate hash")
	}
	if cfg.Relocate != nil {
		if cfg.Relocate.Offset < 0 || cfg.Relocate.Capacity < 1 || !hash(cfg.Relocate.ExpectedSHA256) {
			return cfg, errors.New("invalid relocation site")
		}
	}
	return cfg, nil
}

// Check validates the plan's config and that content is one acceptable CA certificate. It does not
// need an image, so an administrator can reject incompatible content before building.
func (a Adapter) Check(plan overlay.Plan, content overlay.Content) error {
	cfg, err := decodePlan(plan)
	if err != nil {
		return err
	}
	der, err := certificate(content.Data)
	if err != nil {
		return err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return fmt.Errorf("invalid certificate: %w", err)
	}
	if cert.PublicKeyAlgorithm != x509.Ed25519 {
		return fmt.Errorf("certificate key is %s, not Ed25519", cert.PublicKeyAlgorithm)
	}
	if !cert.BasicConstraintsValid || !cert.IsCA {
		return errors.New("certificate is not a CA")
	}
	if cert.KeyUsage != 0 && cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return errors.New("certificate may not sign certificates")
	}
	if err := cert.CheckSignatureFrom(cert); err != nil {
		return fmt.Errorf("certificate is not a self-signed CA: %w", err)
	}
	if len(der) > cfg.MaxCertificate {
		return fmt.Errorf("certificate is %d bytes, limit is %d", len(der), cfg.MaxCertificate)
	}
	if len(der) > cfg.Certificate.Length {
		if cfg.Relocate == nil {
			return fmt.Errorf("certificate is %d bytes, the anchor holds %d and there is no relocation site", len(der), cfg.Certificate.Length)
		}
		if len(der) > cfg.Relocate.Capacity {
			return fmt.Errorf("certificate is %d bytes, the relocation site holds %d", len(der), cfg.Relocate.Capacity)
		}
	}
	if overlaps(cfg.Certificate.Offset, cfg.Certificate.Offset+cfg.Certificate.Length, cfg.Pointer.Offset, cfg.Pointer.Offset+cfg.Pointer.Width) ||
		overlaps(cfg.Certificate.Offset, cfg.Certificate.Offset+cfg.Certificate.Length, cfg.Length.Offset, cfg.Length.Offset+cfg.Length.Width) ||
		overlaps(cfg.Pointer.Offset, cfg.Pointer.Offset+cfg.Pointer.Width, cfg.Length.Offset, cfg.Length.Offset+cfg.Length.Width) {
		return errors.New("anchor, pointer and length overlap")
	}
	return nil
}

// Resolve verifies the original anchor in this exact image and prepares the certificate, reference
// and length changes. A longer certificate is placed only in the plan's checked relocation site.
func (a Adapter) Resolve(plan overlay.Plan, content overlay.Content, image []byte) (overlay.Change, error) {
	if err := a.Check(plan, content); err != nil {
		return nil, err
	}
	cfg, _ := decodePlan(plan)
	der, _ := certificate(content.Data)
	c, err := readConfig(image, cfg)
	if err != nil {
		return nil, err
	}
	if c.originalHash != cfg.Certificate.SHA256 {
		return nil, errors.New("image does not contain the certificate named by the plan")
	}
	if len(der) > cfg.Certificate.Length {
		if cfg.Relocate == nil {
			return nil, errors.New("certificate does not fit")
		}
		at, err := relocationSite(image, cfg, c)
		if err != nil {
			return nil, err
		}
		c.at = at
	}
	return &change{cfg: cfg, der: der, at: c.at, originalAt: cfg.Certificate.Offset}, nil
}

type current struct {
	pointerValue uint64
	length       int
	at           int
	originalHash string
}

func readConfig(image []byte, cfg config) (current, error) {
	var c current
	if cfg.Length.Offset+cfg.Length.Width > len(image) || cfg.Pointer.Offset+cfg.Pointer.Width > len(image) {
		return c, errors.New("reference lies outside the image")
	}
	c.pointerValue = uint64(read(image, cfg.Pointer))
	if c.pointerValue < cfg.PointerBase {
		return c, errors.New("anchor pointer is below the image base")
	}
	c.at = int(c.pointerValue - cfg.PointerBase)
	if c.at < 0 || c.at > len(image) {
		return c, errors.New("anchor pointer is outside the image")
	}
	c.length = int(read(image, cfg.Length))
	if c.length != cfg.Certificate.Length {
		return c, errors.New("anchor length does not match the plan")
	}
	if c.at != cfg.Certificate.Offset || c.at+c.length > len(image) {
		return c, errors.New("anchor pointer does not match the plan")
	}
	c.originalHash = sum(image[c.at : c.at+c.length])
	return c, nil
}

func relocationSite(image []byte, cfg config, c current) (int, error) {
	r := cfg.Relocate
	if r.Offset+r.Capacity > len(image) {
		return 0, errors.New("relocation site lies outside the image")
	}
	if r.Offset < 0 || overlaps(r.Offset, r.Offset+r.Capacity, cfg.Pointer.Offset, cfg.Pointer.Offset+cfg.Pointer.Width) ||
		overlaps(r.Offset, r.Offset+r.Capacity, cfg.Length.Offset, cfg.Length.Offset+cfg.Length.Width) ||
		overlaps(r.Offset, r.Offset+r.Capacity, c.at, c.at+c.length) {
		return 0, errors.New("relocation site overlaps the anchor or its reference")
	}
	if sum(image[r.Offset:r.Offset+r.Capacity]) != r.ExpectedSHA256 {
		return 0, errors.New("relocation site is not the checked empty region")
	}
	return r.Offset, nil
}

func overlaps(a0, a1, b0, b1 int) bool { return a0 < b1 && b0 < a1 }

type change struct {
	cfg        config
	der        []byte
	at         int
	originalAt int
}

func (c *change) Spans() []overlay.Span {
	s := []overlay.Span{{Start: c.cfg.Length.Offset, End: c.cfg.Length.Offset + c.cfg.Length.Width},
		{Start: c.at, End: c.at + len(c.der)}}
	if c.at != c.originalAt {
		s = append(s, overlay.Span{Start: c.cfg.Pointer.Offset, End: c.cfg.Pointer.Offset + c.cfg.Pointer.Width})
	}
	return s
}

func (c *change) Apply(image []byte) error {
	copy(image[c.at:], c.der)
	put(image, c.cfg.Length, uint64(len(c.der)))
	if c.at != c.originalAt {
		put(image, c.cfg.Pointer, uint64(c.cfg.PointerBase)+uint64(c.at))
	}
	return nil
}

func (c *change) Verify(image []byte) error {
	ptr := uint64(read(image, c.cfg.Pointer))
	if ptr != uint64(c.cfg.PointerBase)+uint64(c.at) {
		return errors.New("anchor pointer was not changed")
	}
	if n := read(image, c.cfg.Length); n != uint64(len(c.der)) {
		return errors.New("anchor length was not changed")
	}
	if c.at+len(c.der) > len(image) || !bytes.Equal(image[c.at:c.at+len(c.der)], c.der) {
		return errors.New("anchor certificate was not changed")
	}
	return nil
}

func certificate(data []byte) ([]byte, error) {
	rest := data
	block, rest := pem.Decode(data)
	if block != nil {
		if block.Type != "CERTIFICATE" || len(bytes.TrimSpace(rest)) != 0 {
			return nil, errors.New("content must contain one PEM certificate and nothing else")
		}
		data = block.Bytes
	}
	cert, err := x509.ParseCertificate(data)
	if err != nil {
		return nil, fmt.Errorf("invalid certificate: %w", err)
	}
	if !bytes.Equal(cert.Raw, data) {
		return nil, errors.New("certificate has data after its DER encoding")
	}
	return cert.Raw, nil
}

func read(image []byte, f field) uint64 {
	switch f.Width {
	case 2:
		return uint64(binary.LittleEndian.Uint16(image[f.Offset:]))
	default:
		return uint64(binary.LittleEndian.Uint32(image[f.Offset:]))
	}
}

func put(image []byte, f field, v uint64) {
	if f.Width == 2 {
		binary.LittleEndian.PutUint16(image[f.Offset:], uint16(v))
		return
	}
	binary.LittleEndian.PutUint32(image[f.Offset:], uint32(v))
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hash(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// Adapter is the x509-anchor adapter.
type Adapter struct{}

var _ overlay.Adapter = Adapter{}
