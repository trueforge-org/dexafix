package scalesim

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

func TestTheClientSendsUntidyRequestsLikeTheFirmware(t *testing.T) {
	cases := []struct {
		name string
		o    ClientOptions
	}{
		{"content length", ClientOptions{}},
		{"small writes", ClientOptions{WriteSize: 3}},
		{"chunked", ClientOptions{Chunked: true}},
		{"chunked, one byte chunks, small writes", ClientOptions{Chunked: true, ChunkSize: 1, WriteSize: 7}},
		{"chunked with a trailer", ClientOptions{Chunked: true, Trailers: true}},
		{"duplicate headers and trailers", ClientOptions{Chunked: true, Trailers: true, DuplicateHeaders: true}},
		{"duplicate headers", ClientOptions{DuplicateHeaders: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rg := newRig(t, WBS13, c.o)
			res, err := rg.scale.Session(context.Background(), rg.client)
			if err != nil || res.Err() != nil {
				t.Fatalf("%v / %v", err, res.Err())
			}
			r := rg.fake.reqs[1]
			if r.Proto != "HTTP/1.1" || r.ContentType != "application/x-www-form-urlencoded" {
				t.Fatalf("%+v", r)
			}
			if c.o.Chunked != (len(r.TE) == 1 && r.TE[0] == "chunked") || c.o.Chunked == (r.ContentLen > 0) {
				t.Fatalf("framing %+v", r)
			}
			if c.o.DuplicateHeaders != (len(r.Accept) == 2) {
				t.Fatalf("accept %v", r.Accept)
			}
			if c.o.Trailers && c.o.Chunked {
				want := 1
				if c.o.DuplicateHeaders {
					want = 2
				}
				if len(r.Trailer["X-Scale-Trace"]) != want {
					t.Fatalf("trailer %v", r.Trailer)
				}
			}
		})
	}
}

func TestTheClientSpeaksTLS12WithOneSuiteAndNoCertificateCheck(t *testing.T) {
	f := newFake(WBS13, testMAC, testSecret)
	addr := f.startTLS(t, nil)
	s, _ := New(WBS13, testMAC, testSecret)
	s.Transport = "https"
	s.Clock = f.clock.Now
	c, err := s.NewClient(addr, ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	res, err := s.Session(context.Background(), c)
	if err != nil || res.Err() != nil {
		t.Fatalf("%v / %v", err, res.Err())
	}
	st := f.reqs[0].TLS
	if st == nil || st.Version != tls.VersionTLS12 || st.CipherSuite != DefaultCipherSuite || st.NegotiatedProtocol == "h2" || f.reqs[0].Proto != "HTTP/1.1" || st.DidResume {
		t.Fatalf("%+v", st)
	}
	if c.Dials != 1 {
		t.Fatalf("%d dials", c.Dials)
	}
	// the link is https in the session form
	if !strings.Contains(f.reqs[1].RawBody, "httpslink=2") {
		t.Fatalf("%s", f.reqs[1].RawBody)
	}
}

func TestTLSFailures(t *testing.T) {
	ctx := context.Background()
	f := newFake(WBS13, testMAC, testSecret)

	// the server accepts another suite only
	addr := f.startTLS(t, &tls.Config{MaxVersion: tls.VersionTLS12, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384}})
	c := NewClient(ClientOptions{Scheme: "https", Addr: addr})
	if _, err := c.Do(ctx, "/once", "", "action=get"); err == nil {
		t.Fatal("a server that wants another suite")
	}

	// the server only does TLS 1.3
	addr = f.startTLS(t, &tls.Config{MinVersion: tls.VersionTLS13})
	c = NewClient(ClientOptions{Scheme: "https", Addr: addr})
	if _, err := c.Do(ctx, "/once", "", "action=get"); err == nil {
		t.Fatal("TLS 1.3 only")
	}

	// a record longer than the limit in the handshake (the certificate)
	addr = f.startTLS(t, nil)
	c = NewClient(ClientOptions{Scheme: "https", Addr: addr, HandshakeLimit: 200})
	_, err := c.Do(ctx, "/once", "", "action=get")
	if err == nil || !strings.Contains(err.Error(), "the firmware accepts 200") {
		t.Fatal(err)
	}
	// the same server is fine with the real limit, and another suite can be asked for
	c = NewClient(ClientOptions{Scheme: "https", Addr: addr, CipherSuite: tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256})
	if _, err = c.Do(ctx, "/once", "", "action=get"); err != nil {
		t.Fatal(err)
	}
}

func TestTheRecordGuardCountsRecordsAcrossReads(t *testing.T) {
	g := &recordGuard{limit: 10}
	rec := func(n int) []byte { return append([]byte{22, 3, 3, byte(n >> 8), byte(n)}, make([]byte, n)...) }
	var stream []byte
	stream = append(stream, rec(10)...)
	stream = append(stream, rec(0)...)
	stream = append(stream, rec(7)...)
	for i := range stream { // byte by byte: headers and bodies split across reads
		g.scan(stream[i : i+1])
	}
	if g.err != nil {
		t.Fatal(g.err)
	}
	g.scan(rec(11)[:5])
	if g.err == nil {
		t.Fatal("11 > 10")
	}
	g.scan([]byte{1, 2, 3}) // nothing more happens once it failed
}

func TestRetriesAfterATransportFailure(t *testing.T) {
	f := newFake(WBS13, testMAC, testSecret)
	addr := f.start(t)
	ctx := context.Background()
	dials := 0
	dial := func(ctx context.Context, n, a string) (net.Conn, error) {
		dials++
		if dials <= 2 {
			return nil, errors.New("no route")
		}
		var d net.Dialer
		return d.DialContext(ctx, n, a)
	}
	c := NewClient(ClientOptions{Addr: addr, Dial: dial, Retries: 1})
	if _, err := c.Do(ctx, "/once", "", "action=get"); err == nil || c.Attempts != 2 {
		t.Fatal(err, c.Attempts)
	}
	if _, err := c.Do(ctx, "/once", "", "action=get"); err != nil || c.Attempts != 3 || c.Dials != 1 {
		t.Fatal(err, c.Attempts, c.Dials)
	}
	// a stale kept-alive connection is replaced
	c.conn.Close()
	if _, err := c.Do(ctx, "/once", "", "action=get"); err != nil || c.Dials != 2 {
		t.Fatal(err, c.Dials)
	}
	cx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.Do(cx, "/once", "", "action=get"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if c.Close() != nil || c.Close() != nil {
		t.Fatal("close twice")
	}
	// a deadline from the context reaches the connection
	dl, stop := context.WithTimeout(ctx, time.Minute)
	defer stop()
	if _, err := c.Do(dl, "/once", "", "action=get"); err != nil {
		t.Fatal(err)
	}
}

func TestAServerThatKeepsTheConnectionOpenIsReused(t *testing.T) {
	rg := newRig(t, WBS13, ClientOptions{})
	for i := 0; i < 3; i++ {
		if _, err := rg.client.Do(context.Background(), "/once", "", "action=get"); err != nil {
			t.Fatal(err)
		}
	}
	if rg.client.Dials != 1 {
		t.Fatal(rg.client.Dials)
	}
	// Connection: close from the server ends it
	rg.fake.reply("/once get", 200, "application/json", "close", `{"status":0}`)
	if _, err := rg.client.Do(context.Background(), "/once", "", "action=get"); err != nil || rg.client.conn != nil {
		t.Fatal(err)
	}
}

func TestRepliesTheFirmwareCannotReadAreErrors(t *testing.T) {
	cases := map[string]string{
		"chunked":        "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n2\r\n{}\r\n0\r\n\r\n",
		"http 1.0":       "HTTP/1.0 200 OK\r\nContent-Length: 2\r\n\r\n{}",
		"no length":      "HTTP/1.1 200 OK\r\n\r\n{}",
		"bad length":     "HTTP/1.1 200 OK\r\nContent-Length: x\r\n\r\n{}",
		"huge length":    "HTTP/1.1 200 OK\r\nContent-Length: 99999999\r\n\r\n{}",
		"bad status":     "HTTP/1.1 abc OK\r\nContent-Length: 2\r\n\r\n{}",
		"no status line": "\r\n",
		"short body":     "HTTP/1.1 200 OK\r\nContent-Length: 20\r\n\r\n{}",
		"bad header":     "HTTP/1.1 200 OK\r\nbroken header\r\n\r\n",
		"nothing":        "",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			addr := rawServer(t, func(c net.Conn) {
				_, _ = bufio.NewReader(c).ReadString('\n')
				_, _ = c.Write([]byte(raw))
			})
			c := NewClient(ClientOptions{Addr: addr})
			if _, err := c.Do(context.Background(), "/once", "", "action=get"); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestTheRequestBytes(t *testing.T) {
	c := NewClient(ClientOptions{Addr: "x:80", Host: "scale.test", Chunked: true, ChunkSize: 4, Trailers: true, CloseEach: true})
	got := string(c.request("/session", "a=b", "action=new"))
	want := "POST /session?a=b HTTP/1.1\r\nHost: scale.test\r\nContent-Type: application/x-www-form-urlencoded\r\nAccept: */*\r\nConnection: close\r\n" +
		"Transfer-Encoding: chunked\r\nTrailer: X-Scale-Trace\r\n\r\n4\r\naction\r\n"[:0] +
		"Transfer-Encoding: chunked\r\nTrailer: X-Scale-Trace\r\n\r\n4\r\nacti\r\n4\r\non=n\r\n2\r\new\r\n0\r\nX-Scale-Trace: 1\r\n\r\n"
	want = "POST /session?a=b HTTP/1.1\r\nHost: scale.test\r\nContent-Type: application/x-www-form-urlencoded\r\nAccept: */*\r\nConnection: close\r\n" + want[strings.Index(want, "Transfer-Encoding"):]
	if got != want {
		t.Fatalf("\n%q\n%q", got, want)
	}
	c = NewClient(ClientOptions{Addr: "x:80"})
	if got := string(c.request("/once", "", "")); !strings.HasSuffix(got, "Connection: keep-alive\r\nContent-Length: 0\r\n\r\n") || c.opts.Host != "x:80" {
		t.Fatalf("%q", got)
	}
}
