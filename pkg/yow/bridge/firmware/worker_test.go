package bridgefirmware

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/workerapi"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

const secret = "0123456789abcdef"

// fake is Withings: the CDN over HTTPS and plain HTTP, and the scale server.
type fake struct {
	mu    sync.Mutex
	calls []string
	forms []url.Values

	https, http http.HandlerFunc
	once        string
	session     string
	scale       http.HandlerFunc // replaces the scale server
}

type redirect map[string]struct {
	base string
	rt   http.RoundTripper
}

func (m redirect) RoundTrip(r *http.Request) (*http.Response, error) {
	to, ok := m[r.URL.Scheme+"://"+r.URL.Host]
	if !ok {
		return nil, errors.New("no fake for this address")
	}
	u, _ := url.Parse(to.base)
	c := r.Clone(r.Context())
	c.URL.Scheme, c.URL.Host, c.Host = u.Scheme, u.Host, ""
	return to.rt.RoundTrip(c)
}

func (f *fake) record(r *http.Request, scheme string) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, scheme+" "+r.URL.Path)
	f.forms = append(f.forms, r.PostForm)
}

func (f *fake) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fake) worker(t *testing.T) *Worker {
	t.Helper()
	serve := func(tlsOn bool, scheme string, h func() http.HandlerFunc) *httptest.Server {
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f.record(r, scheme)
			if handler := h(); handler != nil {
				handler(w, r)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		if tlsOn {
			s.StartTLS()
		} else {
			s.Start()
		}
		t.Cleanup(s.Close)
		return s
	}
	secure := serve(true, "https", func() http.HandlerFunc { return f.https })
	plain := serve(false, "http", func() http.HandlerFunc { return f.http })
	scale := serve(true, "scale", func() http.HandlerFunc {
		if f.scale != nil {
			return f.scale
		}
		return func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/once":
				fmt.Fprint(w, f.once)
			case r.PostForm.Get("action") == "new":
				fmt.Fprint(w, f.session)
			default:
				fmt.Fprint(w, `{"status":0,"body":{}}`)
			}
		}
	})
	return New(&http.Client{Transport: redirect{
		"https://" + bridgeapi.FirmwareHost: {secure.URL, secure.Client().Transport},
		"http://" + bridgeapi.FirmwareHost:  {plain.URL, http.DefaultTransport},
		origin:                              {scale.URL, scale.Client().Transport},
	}})
}

func bytesOf(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(b) }
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(code)
	}
}

func run(t *testing.T, w *Worker, p bridgeapi.FirmwarePayload) (bridgeapi.FirmwareResult, error) {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	res, err := w.Handlers()[bridgeapi.KindFirmware](context.Background(), &runner.Job{Job: workerapi.Job{Payload: raw}})
	if err != nil {
		if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "://") {
			t.Fatalf("the error holds a secret or an address: %v", err)
		}
		return bridgeapi.FirmwareResult{}, err
	}
	return res.(bridgeapi.FirmwareResult), nil
}

// wantError checks the text of an error and whether a retry can help.
func wantError(t *testing.T, err error, text string, permanent bool) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) || runner.IsPermanent(err) != permanent {
		t.Errorf("got %v (permanent %v), want %q (permanent %v)", err, runner.IsPermanent(err), text, permanent)
	}
}

// pinned is an image of the size of the WS-30's, which cannot match its hash.
func pinned() []byte {
	f, _ := yowprofile.FirmwareFor("WS30")
	return make([]byte, f.Stock.Size)
}

func TestAPinnedDownloadThatIsNotThePinnedImageIsRefused(t *testing.T) {
	f := &fake{https: bytesOf(pinned())}
	w := f.worker(t)
	_, err := run(t, w, bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WS30"})
	wantError(t, err, "not the pinned one", true)
	if got := f.log(); len(got) != 1 || got[0] != "https /wbs03/wbs03_921_dR7wKb.bin" {
		t.Errorf("calls %v", got)
	}
	f.https = bytesOf([]byte("short"))
	_, err = run(t, w, bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WS30"})
	wantError(t, err, "not the pinned one", true)
}

// The pinned images are not in the repository, so the test pins one of its own.
func TestThePinnedImageIsAccepted(t *testing.T) {
	image := []byte("stock image")
	pinFor = func(name string) (yowprofile.Firmware, bool) {
		f, ok := yowprofile.FirmwareFor(name)
		f.Stock.Size, f.Stock.SHA256 = len(image), sum256(image)
		return f, ok
	}
	t.Cleanup(func() { pinFor = yowprofile.FirmwareFor })
	f := &fake{http: bytesOf(image)} // HTTPS answers 404
	res, err := run(t, f.worker(t), bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WBS03"})
	if err != nil || !res.Offered || res.Model != "WS30" || res.Version != 921 || res.Verified != bridgeapi.VerifiedPinned ||
		string(res.Image) != string(image) || res.SourceURL != "http://cdnfw.withings.net/wbs03/wbs03_921_dR7wKb.bin" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestTheWorkerFallsBackToPlainHTTPWhenTheHashIsKnown(t *testing.T) {
	f := &fake{https: status(http.StatusNotFound), http: bytesOf(pinned())}
	w := f.worker(t)
	_, err := run(t, w, bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WS30"})
	wantError(t, err, "not the pinned one", true)
	if got := f.log(); len(got) != 2 || !strings.HasPrefix(got[1], "http /") {
		t.Errorf("calls %v", got)
	}
	f.http = status(http.StatusServiceUnavailable)
	_, err = run(t, w, bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WS30"})
	wantError(t, err, "HTTP 503", false)
	if ok, after := runner.IsRetryable(err); !ok || after != 7*time.Second {
		t.Errorf("retry after %v", after)
	}
}

func TestAnImageOverTheLimitIsNotReadFurtherNorFetchedAgain(t *testing.T) {
	f := &fake{https: bytesOf(append(pinned(), 0)), http: bytesOf(pinned())}
	_, err := run(t, f.worker(t), bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WS30"})
	wantError(t, err, "too large", true)
	if len(f.log()) != 1 {
		t.Errorf("calls %v", f.log())
	}
}

func TestAPastedAddressIsFetchedOverHTTPSOnly(t *testing.T) {
	image := []byte("firmware")
	f := &fake{https: bytesOf(image)}
	w := f.worker(t)
	address := "https://cdnfw.withings.net/x/y.bin"
	res, err := run(t, w, bridgeapi.FirmwarePayload{Mode: "url", Model: "WBS06", URL: address})
	sum := sha256.Sum256(image)
	if err != nil || !res.Offered || res.Verified != bridgeapi.VerifiedNone || string(res.Image) != "firmware" ||
		res.Size != len(image) || res.SHA256 != hex.EncodeToString(sum[:]) || res.SourceURL != address || res.Model != "WBS06" || res.Version != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	f.https, f.http = status(http.StatusNotFound), bytesOf(image)
	_, err = run(t, w, bridgeapi.FirmwarePayload{Mode: "url", URL: address})
	wantError(t, err, "HTTP 404", true)
	for _, c := range f.log() {
		if strings.HasPrefix(c, "http ") {
			t.Errorf("plain HTTP without a hash: %v", f.log())
		}
	}
	for _, bad := range []string{"http://cdnfw.withings.net/y.bin", "https://example.org/y.bin", "https://169.254.169.254/y.bin"} {
		_, err = run(t, w, bridgeapi.FirmwarePayload{Mode: "url", URL: bad})
		wantError(t, err, "not an address of", true)
	}
}

func TestARedirectAndABrokenTransferAreNotFollowed(t *testing.T) {
	elsewhere := false
	f := &fake{}
	w := f.worker(t)
	p := bridgeapi.FirmwarePayload{Mode: "url", URL: "https://cdnfw.withings.net/y.bin"}
	f.https = func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/y.bin" {
			elsewhere = true
		}
		http.Redirect(rw, r, "https://cdnfw.withings.net/other.bin", http.StatusFound)
	}
	_, err := run(t, w, p)
	wantError(t, err, "HTTP 302", true)
	if elsewhere {
		t.Error("the redirect was followed")
	}
	f.https = func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Length", "100")
		_, _ = rw.Write([]byte("short"))
	}
	_, err = run(t, w, p)
	wantError(t, err, "could not reach", false)
	f.https = func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	_, err = run(t, w, p)
	wantError(t, err, "could not reach", false)
}

func identity() *bridgeapi.FirmwareIdentity {
	return &bridgeapi.FirmwareIdentity{MAC: "00-24-E4-AA-BB-CC", Secret: secret, ModelCode: "WBS06", CurrentFirmware: 100, ManufacturerID: 5}
}

func offer(address, sha string) string {
	return fmt.Sprintf(`{"status":0,"body":{"sessionid":"s1","syp":{"blc":%q,"sha1":%q}}}`, address, sha)
}

const challenge = `{"status":0,"body":{"once":"abc"}}`

func TestALookupDownloadsWhatWithingsOffersTheScale(t *testing.T) {
	image := []byte("offered firmware")
	sum := sha1.Sum(image)
	f := &fake{once: challenge, session: offer("http://cdnfw.withings.net/o.bin", strings.ToUpper(hex.EncodeToString(sum[:]))), http: bytesOf(image)}
	res, err := run(t, f.worker(t), bridgeapi.FirmwarePayload{Mode: "lookup", Identity: identity()})
	if err != nil || !res.Offered || res.Verified != bridgeapi.VerifiedSHA1 || string(res.Image) != string(image) ||
		res.SourceURL != "http://cdnfw.withings.net/o.bin" {
		t.Fatalf("%+v %v", res, err)
	}
	want := []string{"scale /once", "scale /session", "scale /session", "https /o.bin", "http /o.bin"}
	if got := f.log(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("calls %v", got)
	}
	login := f.forms[1]
	hash := sha256.Sum256([]byte("00:24:e4:aa:bb:cc:" + secret + ":abc"))
	if login.Get("auth") != "00:24:e4:aa:bb:cc" || login.Get("hash") != hex.EncodeToString(hash[:]) || login.Get("currentfw") != "100" || login.Get("mfgid") != "5" {
		t.Errorf("login %v", login)
	}
	if end := f.forms[2]; end.Get("action") != "delete" || end.Get("sessionid") != "s1" {
		t.Errorf("end %v", end)
	}
}

func TestALookupReportsNoOfferAndRefusesABadOne(t *testing.T) {
	image := []byte("other")
	sha := strings.Repeat("a", 40)
	for name, c := range map[string]struct {
		once, session, text string
		permanent           bool
	}{
		"bad challenge":     {once: `{"status":0,"body":{"once":""}}`, text: "challenge", permanent: true},
		"long challenge":    {once: `{"status":0,"body":{"once":"` + strings.Repeat("a", 32) + `"}}`, text: "challenge", permanent: true},
		"busy":              {once: `{"status":601}`, text: "busy"},
		"busy api":          {once: `{"status":2555}`, text: "busy"},
		"refused":           {once: challenge, session: `{"status":342}`, text: "give the firmware address", permanent: true},
		"not JSON":          {once: "x", text: "unreadable", permanent: true},
		"no status":         {once: "{}", text: "unreadable", permanent: true},
		"bad body":          {once: `{"status":0,"body":[1]}`, text: "unexpected form", permanent: true},
		"only address":      {once: challenge, session: `{"status":0,"body":{"syp":{"blc":"x"}}}`, text: "incomplete", permanent: true},
		"only hash":         {once: challenge, session: `{"status":0,"body":{"syp":{"sha1":"x"}}}`, text: "incomplete", permanent: true},
		"bad hash":          {once: challenge, session: offer("http://cdnfw.withings.net/o.bin", "abcd"), text: "incomplete", permanent: true},
		"other host":        {once: challenge, session: offer("http://evil.example/o.bin", sha), text: "not an address of", permanent: true},
		"wrong image":       {once: challenge, session: offer("https://cdnfw.withings.net/o.bin", sha), text: "does not match", permanent: true},
		"no such image":     {once: challenge, session: offer("https://cdnfw.withings.net/gone.bin", sha), text: "HTTP 404", permanent: true},
		"oversized session": {once: challenge, session: strings.Repeat("a", maxReply+1), text: "too large", permanent: true},
	} {
		f := &fake{once: c.once, session: c.session}
		f.https = func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/o.bin" {
				_, _ = rw.Write(image)
				return
			}
			rw.WriteHeader(http.StatusNotFound)
		}
		f.http = status(http.StatusNotFound)
		_, err := run(t, f.worker(t), bridgeapi.FirmwarePayload{Mode: "lookup", Identity: identity()})
		t.Run(name, func(t *testing.T) { wantError(t, err, c.text, c.permanent) })
	}

	f := &fake{once: challenge, session: `{"status":0,"body":{"sessionid":"s1"}}`}
	res, err := run(t, f.worker(t), bridgeapi.FirmwarePayload{Mode: "lookup", Model: "WBS06", Identity: identity()})
	if err != nil || res.Offered || res.Image != nil || res.Model != "WBS06" || len(f.log()) != 3 {
		t.Errorf("no offer: %+v %v %v", res, err, f.log())
	}
}

func TestAScaleServerThatWantsACertificateIsReported(t *testing.T) {
	s := httptest.NewUnstartedServer(http.NotFoundHandler())
	s.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS12}
	s.StartTLS()
	defer s.Close()
	w := New(&http.Client{Transport: redirect{origin: {s.URL, s.Client().Transport}}})
	_, err := run(t, w, bridgeapi.FirmwarePayload{Mode: "lookup", Identity: identity()})
	wantError(t, err, "certificate that only the scale has", true)

	w = New(&http.Client{Transport: redirect{}})
	_, err = run(t, w, bridgeapi.FirmwarePayload{Mode: "lookup", Identity: identity()})
	wantError(t, err, "could not reach", false)
}

// clientIdentity makes a self-signed client certificate and its key, both PEM.
func clientIdentity(t *testing.T) (*x509.Certificate, string, string) {
	t.Helper()
	key := must.Value(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "scale"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der := must.Value(x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key))
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: must.Value(x509.MarshalECPrivateKey(key))})
	return must.Value(x509.ParseCertificate(der)), string(certPEM), string(keyPEM)
}

// certServer is a scale server that only talks to a client whose certificate trusted signed, and a
// worker whose transport is a real one (only that can be given a client certificate) and dials it.
func certServer(t *testing.T, trusted *x509.Certificate) *Worker {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(trusted)
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/once" {
			fmt.Fprint(w, challenge)
			return
		}
		fmt.Fprint(w, `{"status":0,"body":{"sessionid":"s1"}}`)
	}))
	s.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS12}
	s.StartTLS()
	t.Cleanup(s.Close)
	transport := s.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com" // the name of httptest's certificate
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	return New(&http.Client{Transport: transport})
}

func TestALookupPresentsTheGivenClientCertificate(t *testing.T) {
	cert, certPEM, keyPEM := clientIdentity(t)
	other, otherPEM, otherKey := clientIdentity(t)
	w := certServer(t, cert)
	p := bridgeapi.FirmwarePayload{Mode: "lookup", Identity: identity(), ClientCertPEM: certPEM, ClientKeyPEM: keyPEM}

	res, err := run(t, w, p)
	if err != nil || res.Offered {
		t.Fatalf("with the certificate: %+v %v", res, err)
	}
	_, err = run(t, w, bridgeapi.FirmwarePayload{Mode: "lookup", Identity: identity()})
	wantError(t, err, "certificate that only the scale has", true)

	_, err = run(t, certServer(t, other), p)
	wantError(t, err, "did not accept the given client certificate", true)

	p.ClientCertPEM, p.ClientKeyPEM = certPEM, otherKey
	_, err = run(t, w, p)
	wantError(t, err, "do not form a valid pair", true)

	// A transport without a TLS configuration of its own gets one.
	if _, has, err := New(&http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{}).DialContext}}).clientFor("WBS06", certPEM, keyPEM); err != nil || !has {
		t.Errorf("plain transport: %v %v", has, err)
	}

	// A transport that is not a real one is used as it is.
	p.ClientCertPEM = otherPEM
	f := &fake{once: challenge, session: `{"status":0,"body":{"sessionid":"s1"}}`}
	if res, err := run(t, f.worker(t), p); err != nil || res.Offered {
		t.Errorf("test transport: %+v %v", res, err)
	}
}

func TestAWBSS08LookupLogsInAtItsFactoryHost(t *testing.T) {
	if lookupOrigin("WBS08") != wbs08Origin || lookupOrigin("WBS06") != origin {
		t.Fatalf("origins %q %q", lookupOrigin("WBS08"), lookupOrigin("WBS06"))
	}
	var mu sync.Mutex
	var paths []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch {
		case r.URL.Path == "/once":
			fmt.Fprint(w, challenge)
		case r.PostForm.Get("action") == "new":
			fmt.Fprint(w, `{"status":0,"body":{"sessionid":"s1"}}`)
		default:
			fmt.Fprint(w, `{"status":0,"body":{}}`)
		}
	}))
	defer s.Close()
	w := New(&http.Client{Transport: redirect{wbs08Origin: {s.URL, http.DefaultTransport}}})
	id := identity()
	id.ModelCode = "WBS08"
	res, err := run(t, w, bridgeapi.FirmwarePayload{Mode: "lookup", Identity: id})
	if err != nil || res.Offered {
		t.Fatalf("lookup: %+v %v", res, err)
	}
	mu.Lock()
	calls := append([]string(nil), paths...)
	mu.Unlock()
	if want := []string{"/once", "/session", "/session"}; strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls %v, want %v", calls, want)
	}
}

func TestTheWBS08LookupTrustsItsModelCA(t *testing.T) {
	sum := sha256.Sum256(wbs08ModelCA.Raw)
	if hex.EncodeToString(sum[:]) != "03c1e3947f491418d6c97452c43fd4650dd51c4ef18aa588b9eb04194e7b0ac6" ||
		!wbs08ModelCA.IsCA || wbs08ModelCA.Subject.CommonName != "WBS08" {
		t.Fatalf("model CA: %s %+v", hex.EncodeToString(sum[:]), wbs08ModelCA.Subject)
	}
	if _, err := wbs08ModelCA.Verify(x509.VerifyOptions{Roots: rootsFor("WBS08")}); err != nil {
		t.Fatalf("root pool: %v", err)
	}
	if rootsFor("WBS06") != nil {
		t.Error("a model without a factory CA got one")
	}
	w := New(&http.Client{Transport: &http.Transport{}})
	c, has, err := w.clientFor("WBS08", "", "")
	if err != nil || has || c == w.http {
		t.Fatalf("factory-host client: %v %v", has, err)
	}
	if tr := c.Transport.(allowed).next.(*http.Transport); tr.TLSClientConfig == nil || tr.TLSClientConfig.RootCAs == nil || len(tr.TLSClientConfig.Certificates) != 0 {
		t.Errorf("factory-host TLS: %+v", tr.TLSClientConfig)
	}
	c2, has, err := w.clientFor("WBS06", "", "")
	if err != nil || has || c2 != w.http {
		t.Fatalf("shared client: %v %v", has, err)
	}
	_, certPEM, keyPEM := clientIdentity(t)
	c3, has, err := w.clientFor("WBS08", certPEM, keyPEM)
	if err != nil || !has {
		t.Fatalf("factory-host certificate: %v %v", has, err)
	}
	if tr := c3.Transport.(allowed).next.(*http.Transport); tr.TLSClientConfig == nil || tr.TLSClientConfig.RootCAs == nil || len(tr.TLSClientConfig.Certificates) != 1 {
		t.Errorf("factory-host certificate TLS: %+v", tr.TLSClientConfig)
	}
}

func TestBadJobsAreRefusedWithoutARequest(t *testing.T) {
	f := &fake{}
	w := f.worker(t)
	bad := identity()
	bad.MAC = "nope"
	for text, p := range map[string]bridgeapi.FirmwarePayload{
		"no pinned firmware":     {Mode: "pinned", Model: "WBS99"},
		"invalid scale identity": {Mode: "lookup", Identity: bad},
		"lookup values":          {Mode: "lookup"},
		"unknown way":            {Mode: "guess"},
	} {
		_, err := run(t, w, p)
		wantError(t, err, text, true)
	}
	_, err := w.Handlers()[bridgeapi.KindFirmware](context.Background(), &runner.Job{Job: workerapi.Job{Payload: []byte("{")}})
	wantError(t, err, "unreadable job", true)
	if len(f.log()) != 0 {
		t.Errorf("calls %v", f.log())
	}
}

func TestACancelledJobIsNotAFailedOne(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &fake{https: func(rw http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	}, http: bytesOf(pinned())}
	raw, _ := json.Marshal(bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WS30"})
	_, err := f.worker(t).Handlers()[bridgeapi.KindFirmware](ctx, &runner.Job{Job: workerapi.Job{Payload: raw}})
	if !errors.Is(err, context.Canceled) || len(f.log()) != 1 {
		t.Errorf("%v %v", err, f.log())
	}
}

func TestTheWorkerSendsToWithingsOnly(t *testing.T) {
	for _, w := range []*Worker{New(nil), New(&http.Client{})} {
		_, err := w.http.Get("https://example.org/") //nolint:bodyclose // refused before a connection
		if !errors.Is(err, errAddress) {
			t.Errorf("%v", err)
		}
		if w.http.Timeout != timeout || w.http.CheckRedirect == nil || w.http.Jar != nil {
			t.Errorf("client %+v", w.http)
		}
	}
}

func TestAKnownImageIsCheckedAgainstWhatTheLeaseSays(t *testing.T) {
	image := []byte("a known image")
	const address = "http://cdnfw.withings.net/x/y.bin"
	p := bridgeapi.FirmwarePayload{Mode: "known", Model: "WSD01", Version: 7, URL: address, Size: len(image), SHA256: sum256(image)}
	f := &fake{https: status(http.StatusNotFound), http: bytesOf(image)}
	w := f.worker(t)
	res, err := run(t, w, p)
	if err != nil || res.Model != "WSD01" || res.Version != 7 || res.Verified != bridgeapi.VerifiedPinned || res.SourceURL != address {
		t.Fatalf("%+v %v", res, err)
	}
	f.http = bytesOf([]byte("another image"))
	_, err = run(t, w, p)
	wantError(t, err, "not the known one", true)
	f.http = bytesOf([]byte("short"))
	_, err = run(t, w, p)
	wantError(t, err, "not the known one", true)
	f.http = bytesOf([]byte("a much longer image than the lease says"))
	_, err = run(t, w, p)
	wantError(t, err, "too large", true)

	// Without a hash nothing checks the bytes, so only HTTPS is tried.
	p = bridgeapi.FirmwarePayload{Mode: "known", Model: "WS50", Version: 1701, URL: "https://cdnfw.withings.net/x/y.bin"}
	f.https = bytesOf(image)
	if res, err = run(t, w, p); err != nil || res.Verified != bridgeapi.VerifiedNone || res.Size != len(image) {
		t.Fatalf("%+v %v", res, err)
	}
	before := len(f.log())
	f.https = status(http.StatusNotFound)
	_, err = run(t, w, p)
	wantError(t, err, "HTTP 404", true)
	if got := f.log()[before:]; len(got) != 1 {
		t.Errorf("calls %v", got)
	}
	p.URL = address
	_, err = run(t, w, p)
	wantError(t, err, "not an address", true)
}

func TestThePinnedStockImageOfTheSleepMatIsFetched(t *testing.T) {
	image := []byte("sleep mat stock image")
	sleepPinFor = func(name string) (yowprofile.SleepFirmware, bool) {
		f, ok := yowprofile.SleepFirmwareFor(name)
		f.Stock.Size, f.Stock.SHA256 = len(image), sum256(image)
		return f, ok
	}
	t.Cleanup(func() { sleepPinFor = yowprofile.SleepFirmwareFor })
	f := &fake{https: bytesOf(image)}
	res, err := run(t, f.worker(t), bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WSM02"})
	if err != nil || !res.Offered || res.Model != "WSM02" || res.Version != 6201 || res.Verified != bridgeapi.VerifiedPinned ||
		string(res.Image) != string(image) || res.SourceURL != "https://cdnfw.withings.net/wsm02/wsm02_6201_ecJHuz.bin" {
		t.Fatalf("%+v %v", res, err)
	}
	if got := f.log(); len(got) != 1 || got[0] != "https /wsm02/wsm02_6201_ecJHuz.bin" {
		t.Errorf("calls %v", got)
	}
	f.https = bytesOf([]byte("another"))
	_, err = run(t, f.worker(t), bridgeapi.FirmwarePayload{Mode: "pinned", Model: "WSM02"})
	wantError(t, err, "not the pinned one", true)
}
