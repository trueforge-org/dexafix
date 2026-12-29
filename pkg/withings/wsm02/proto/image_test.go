package matproto

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestImageFrameWritesBinaryRepliesWithSafeHeaders(t *testing.T) {
	now := time.Date(2026, 12, 28, 21, 24, 5, 0, time.UTC)
	header := map[string]string{
		"Accept-Ranges":          "bytes",
		"Content-Type":           "application/octet-stream",
		"Connection":             "keep-alive",
		"X-Content-Type-Options": "nosniff",
		"Content-Range":          "bytes 0-3/10",
		"Content-Length":         "4",
	}
	got, err := ImageFrame(now, "GET", 206, header, []byte("0123"))
	want := "HTTP/1.1 206 Partial Content\r\n" +
		"Date: Mon, 28 Dec 2026 21:24:05 GMT\r\n" +
		"Accept-Ranges: bytes\r\n" +
		"Connection: keep-alive\r\n" +
		"Content-Length: 4\r\n" +
		"Content-Range: bytes 0-3/10\r\n" +
		"Content-Type: application/octet-stream\r\n" +
		"X-Content-Type-Options: nosniff\r\n\r\n0123"
	if err != nil || string(got) != want {
		t.Fatalf("got  %q\nwant %q\n%v", got, want, err)
	}
	head, err := ImageFrame(now, "HEAD", 200, map[string]string{"Connection": "keep-alive", "Content-Length": "10"}, nil)
	if err != nil || !strings.HasSuffix(string(head), "Connection: keep-alive\r\nContent-Length: 10\r\n\r\n") {
		t.Fatalf("HEAD %q %v", head, err)
	}
	if b, err := ImageFrame(now, "GET", 404, map[string]string{"Connection": "keep-alive", "Content-Length": "0"}, nil); err != nil ||
		!strings.HasPrefix(string(b), "HTTP/1.1 404 Not Found\r\n") || !strings.HasSuffix(string(b), "\r\n\r\n") {
		t.Fatalf("404 %q %v", b, err)
	}
	for status, reason := range map[int]string{200: "OK", 206: "Partial Content", 404: "Not Found", 405: "Method Not Allowed", 416: "Range Not Satisfiable", 503: "Service Unavailable"} {
		h := map[string]string{"Connection": "keep-alive", "Content-Length": "0"}
		if status == 200 || status == 206 {
			h["Content-Length"] = "1"
		}
		b, err := ImageFrame(now, "GET", status, h, []byte("x")[:lenFor(status)])
		if err != nil || !strings.HasPrefix(string(b), "HTTP/1.1 "+itoa(status)+" "+reason+"\r\n") {
			t.Errorf("%d: %q %v", status, b, err)
		}
	}
}

func lenFor(status int) int {
	if status == 200 || status == 206 {
		return 1
	}
	return 0
}

func TestImageFrameRefusesBadInput(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	good := func() map[string]string {
		return map[string]string{"Connection": "keep-alive", "Content-Length": "2"}
	}
	for name, c := range map[string]struct {
		method string
		status int
		header map[string]string
		body   []byte
	}{
		"method":          {"POST", 200, good(), []byte("ab")},
		"status":          {"GET", 999, good(), []byte("ab")},
		"unknown header":  {"GET", 200, map[string]string{"Connection": "keep-alive", "Content-Length": "2", "X-Other": "1"}, []byte("ab")},
		"crlf value":      {"GET", 200, map[string]string{"Connection": "keep-alive", "Content-Length": "2", "Content-Type": "a\r\nb"}, []byte("ab")},
		"no connection":   {"GET", 200, map[string]string{"Content-Length": "2"}, []byte("ab")},
		"closing":         {"GET", 200, map[string]string{"Connection": "close", "Content-Length": "2"}, []byte("ab")},
		"no length":       {"GET", 200, map[string]string{"Connection": "keep-alive"}, []byte("ab")},
		"bad length":      {"GET", 200, map[string]string{"Connection": "keep-alive", "Content-Length": "x"}, []byte("ab")},
		"negative length": {"GET", 200, map[string]string{"Connection": "keep-alive", "Content-Length": "-1"}, []byte("ab")},
		"length mismatch": {"GET", 200, good(), []byte("a")},
		"head with body":  {"HEAD", 200, good(), []byte("ab")},
		"allowed allow":   {"GET", 405, map[string]string{"Connection": "keep-alive", "Content-Length": "0", "Allow": "GET, HEAD"}, nil},
		"allowed retry":   {"GET", 503, map[string]string{"Connection": "keep-alive", "Content-Length": "0", "Retry-After": "120"}, nil},
	} {
		_, err := ImageFrame(now, c.method, c.status, c.header, c.body)
		wantErr := name != "allowed allow" && name != "allowed retry"
		if wantErr != errors.Is(err, ErrReply) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
