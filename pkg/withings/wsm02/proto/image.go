package matproto

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// PathFirmware is the prefix of the firmware image download route.
const PathFirmware = "/fw/"

// MaxOfferURL bounds the image address carried in syp.blc.
const MaxOfferURL = 512

func firmwarePath(path string) (string, bool) {
	token, ok := strings.CutPrefix(path, PathFirmware)
	token = strings.ToLower(token)
	if !ok || len(token) != 16 || strings.Trim(token, "0123456789abcdef") != "" {
		return "", false
	}
	return token, true
}

var imageReasons = map[int]string{
	200: "OK",
	206: "Partial Content",
	404: "Not Found",
	405: "Method Not Allowed",
	416: "Range Not Satisfiable",
	503: "Service Unavailable",
}

// imageHeaderOrder is the only set of headers the firmware image reply may carry.
var imageHeaderOrder = []string{
	"Accept-Ranges", "Allow", "Connection", "Content-Length", "Content-Range",
	"Content-Type", "Retry-After", "X-Content-Type-Options",
}

func imageHeaderAllowed(name string) bool {
	for _, allowed := range imageHeaderOrder {
		if name == allowed {
			return true
		}
	}
	return false
}

// ImageFrame writes the bytes of an HTTP/1.1 reply for the firmware image route. The date and
// status line are added here; every header in header is written in a fixed order and must be one
// of the binary route's headers, without CR or LF in its value. Content-Length is required and
// must match body for GET; a HEAD reply has no body and keeps the image's length.
func ImageFrame(now time.Time, method string, status int, header map[string]string, body []byte) ([]byte, error) {
	if method != "GET" && method != "HEAD" {
		return nil, ErrReply
	}
	reason := imageReasons[status]
	if reason == "" {
		return nil, ErrReply
	}
	for name, value := range header {
		if !imageHeaderAllowed(name) || strings.ContainsAny(value, "\r\n\x00") {
			return nil, ErrReply
		}
	}
	conn, ok := header["Connection"]
	if !ok || !strings.EqualFold(conn, "keep-alive") {
		return nil, ErrReply
	}
	length, ok := header["Content-Length"]
	n, err := strconv.Atoi(length)
	if !ok || err != nil || n < 0 {
		return nil, ErrReply
	}
	if method == "GET" && len(body) != n || method == "HEAD" && len(body) != 0 {
		return nil, ErrReply
	}
	var b strings.Builder
	b.WriteString("HTTP/1.1 " + strconv.Itoa(status) + " " + reason + "\r\n")
	b.WriteString("Date: " + now.UTC().Format("Mon, 02 Jan 2006 15:04:05") + " GMT\r\n")
	names := make([]string, 0, len(header))
	for name := range header {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		b.WriteString(name + ": " + header[name] + "\r\n")
	}
	b.WriteString("\r\n")
	raw := []byte(b.String())
	if method == "GET" && len(body) > 0 {
		raw = append(raw, body...)
	}
	return raw, nil
}
