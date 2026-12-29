package matextras

import (
	"crypto/sha1" //nolint:gosec // The mat checks the image with SHA-1.
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// An update over Wi-Fi is offered only with both sides of the bed empty, and the mat checks no
// signature: whoever answers the check-in can install firmware.
const (
	// MaxOfferings is how often one staged image is offered.
	MaxOfferings = 3
	// OfferLifetime ends a staged image that nobody fetches; one with a part served within
	// OfferGrace is kept.
	OfferLifetime = 2 * time.Hour
	OfferGrace    = 10 * time.Minute
	// TokenSize is the number of hex digits of an image token.
	TokenSize = 16

	imagePrefix = "/fw/"
)

var (
	// ErrOffer is returned for an offer with a bad scheme, host, token or an empty image.
	ErrOffer = errors.New("matextras: not a valid firmware offer")
	// ErrRange is returned for a Range header that gets 416.
	ErrRange = errors.New("matextras: range not satisfiable")
)

// Offer are the two keys the syp object of the /session new reply carries beside utc.
type Offer struct {
	BLC  string `json:"blc"`  // where the image is; it holds the token, so do not log it
	SHA1 string `json:"sha1"` // of the image, in hex
}

// NewOffer builds the keys for an image served at scheme://host/fw/<token>?v=1. scheme is "https"
// or "http", host is "name:port" and token is 16 lower-case hex digits, random per staged image.
func NewOffer(scheme, host, token string, image []byte) (Offer, error) {
	if scheme != "https" && scheme != "http" || host == "" || strings.ContainsAny(host, "/?#@\\ \r\n\t\x00") ||
		!validToken(token) || len(image) == 0 {
		return Offer{}, ErrOffer
	}
	return Offer{BLC: scheme + "://" + host + imagePrefix + token + "?v=1", SHA1: ImageSHA1(image)}, nil
}

// ImageSHA1 is the digest the mat compares with sha1, in hex.
func ImageSHA1(image []byte) string {
	sum := sha1.Sum(image) //nolint:gosec // The mat's format.
	return hex.EncodeToString(sum[:])
}

// ParseImagePath returns the token of a request path /fw/<token>.
func ParseImagePath(path string) (string, bool) {
	token, ok := strings.CutPrefix(path, imagePrefix)
	token = strings.ToLower(token)
	if !ok || !validToken(token) {
		return "", false
	}
	return token, true
}

func validToken(token string) bool {
	return len(token) == TokenSize && strings.Trim(token, "0123456789abcdef") == ""
}

// ParseRange reads a Range header for an image of size bytes. An empty header is the whole image
// (partial false). "bytes=a-b" and "bytes=a-" are served, the end cut to the image; only the first
// of several ranges counts. A suffix range and anything else is ErrRange.
func ParseRange(header string, size int) (first, last int, partial bool, err error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0, size - 1, false, nil
	}
	if len(header) < 6 || !strings.EqualFold(header[:6], "bytes=") {
		return 0, 0, false, ErrRange
	}
	spec, _, _ := strings.Cut(header[6:], ",")
	from, to, ok := strings.Cut(strings.TrimSpace(spec), "-")
	if !ok {
		return 0, 0, false, ErrRange
	}
	start, ok := position(from)
	end := uint64(size) - 1
	if to != "" {
		n, endOK := position(to)
		ok = ok && endOK
		end = min(end, n)
	}
	if !ok || size <= 0 || start >= uint64(size) || end < start {
		return 0, 0, false, ErrRange
	}
	return int(start), int(end), true, nil
}

// position reads the digits of a range; a number too large for 64 bits counts as the largest.
func position(s string) (uint64, bool) {
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil || errors.Is(err, strconv.ErrRange)
}

// ImageReply is what the /fw route answers.
type ImageReply struct {
	Status int
	Header map[string]string
	Body   []byte
}

// ServeImage answers a HEAD or GET for a known token. The caller answers UnknownImageReply for a
// token it does not know or that ran out, and BedOccupiedReply while someone is in the bed and
// nothing was served yet.
func ServeImage(method, rangeHeader string, image []byte) ImageReply {
	r := ImageReply{Status: 200, Header: map[string]string{
		"Accept-Ranges":          "bytes",
		"Content-Type":           "application/octet-stream",
		"Connection":             "keep-alive",
		"X-Content-Type-Options": "nosniff",
		"Content-Length":         strconv.Itoa(len(image)),
	}}
	switch method {
	case "HEAD":
		return r
	case "GET":
	default:
		return ImageReply{Status: 405, Header: map[string]string{"Allow": "GET, HEAD", "Content-Length": "0"}}
	}
	first, last, partial, err := ParseRange(rangeHeader, len(image))
	if err != nil {
		return ImageReply{Status: 416, Header: map[string]string{
			"Content-Range":  "bytes */" + strconv.Itoa(len(image)),
			"Content-Length": "0",
		}}
	}
	r.Body = image
	if partial {
		r.Status, r.Body = 206, image[first:last+1]
		r.Header["Content-Range"] = "bytes " + strconv.Itoa(first) + "-" + strconv.Itoa(last) + "/" + strconv.Itoa(len(image))
		r.Header["Content-Length"] = strconv.Itoa(len(r.Body))
	}
	return r
}

// UnknownImageReply is the answer for an unknown or expired token.
func UnknownImageReply() ImageReply {
	return ImageReply{Status: 404, Header: map[string]string{"Content-Length": "0"}}
}

// BedOccupiedReply holds a download back while someone is in the bed.
func BedOccupiedReply() ImageReply {
	return ImageReply{Status: 503, Header: map[string]string{"Retry-After": "120", "Content-Length": "0"}}
}
