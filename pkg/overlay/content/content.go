// Package content validates the public data an overlay supplies. Content is immutable and is
// identified by the SHA-256 of its canonical bytes. The first kind is one X.509 certificate in PEM
// or DER; private keys are data of their own and are never accepted as overlay content.
package content

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
)

// MediaTypeX509CA is the media type of an X.509 CA certificate stored as DER.
const MediaTypeX509CA = "application/x-x509-ca-cert"

// MaxBytes bounds one piece of overlay content. Certificates are small; the limit keeps an upload
// and the stored bytes in the library bounded.
const MaxBytes = 64 << 10

// Refusals of content that is not one bounded X.509 certificate.
var (
	ErrEmpty          = errors.New("content is empty")
	ErrTooLarge       = errors.New("content is too large")
	ErrNotCertificate = errors.New("content is not one X.509 certificate")
	ErrPrivateKey     = errors.New("content is a private key, not a certificate")
)

// Certificate accepts one X.509 certificate as PEM or DER, refuses private keys, enforces MaxBytes
// and returns the certificate's canonical DER bytes.
func Certificate(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, ErrEmpty
	}
	if len(data) > MaxBytes {
		return nil, ErrTooLarge
	}
	der := data
	if block, tail := pem.Decode(data); block != nil {
		if block.Type != "CERTIFICATE" {
			if isPrivateKeyBlock(block.Type) {
				return nil, ErrPrivateKey
			}
			return nil, ErrNotCertificate
		}
		if len(bytes.TrimSpace(tail)) != 0 {
			if isPrivateKeyPEM(tail) {
				return nil, ErrPrivateKey
			}
			return nil, ErrNotCertificate
		}
		der = block.Bytes
	} else if trimmed := bytes.TrimSpace(data); bytes.HasPrefix(trimmed, []byte("-----BEGIN")) {
		block, tail := pem.Decode(trimmed)
		if block == nil {
			return nil, ErrNotCertificate
		}
		if block.Type != "CERTIFICATE" {
			if isPrivateKeyBlock(block.Type) {
				return nil, ErrPrivateKey
			}
			return nil, ErrNotCertificate
		}
		if len(bytes.TrimSpace(tail)) != 0 {
			if isPrivateKeyPEM(tail) {
				return nil, ErrPrivateKey
			}
			return nil, ErrNotCertificate
		}
		der = block.Bytes
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		if parsesAsPrivateKey(der) {
			return nil, ErrPrivateKey
		}
		return nil, ErrNotCertificate
	}
	if !bytes.Equal(cert.Raw, der) {
		return nil, ErrNotCertificate
	}
	if len(cert.Raw) > MaxBytes {
		return nil, ErrTooLarge
	}
	return cert.Raw, nil
}

// SHA256 returns the lowercase hex SHA-256 of data.
func SHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func isPrivateKeyBlock(typ string) bool {
	switch typ {
	case "PRIVATE KEY", "ENCRYPTED PRIVATE KEY", "EC PRIVATE KEY", "RSA PRIVATE KEY", "OPENSSH PRIVATE KEY":
		return true
	}
	return false
}

func isPrivateKeyPEM(data []byte) bool {
	block, _ := pem.Decode(data)
	return block != nil && isPrivateKeyBlock(block.Type)
}

func parsesAsPrivateKey(der []byte) bool {
	if _, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return true
	}
	if _, err := x509.ParseECPrivateKey(der); err == nil {
		return true
	}
	if _, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return true
	}
	return false
}
