// Package bridgefirmware is the yow-firmware worker: it downloads a stock firmware image of a scale
// from Withings, so that the server can keep it. It flashes and patches nothing. The image is the one
// a recipe pins, the one Withings offers a real scale (the worker logs in as that scale, over
// verified HTTPS, and only reads), or the one at an address an administrator pasted.
//
// It talks to Withings' hosts only (the shared scale server, a model's factory host for its lookup
// and the firmware CDN), follows no redirect and has no database. A scale's secret in a job is
// used for that job only and is never logged or put in an error. The backend checks the result again.
package bridgefirmware

import (
	"context"
	"crypto/sha1" // #nosec G505 -- the hash Withings names its offer by; nothing is stored with it
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/netguard"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	bridgeapi "github.com/trueforge-org/dexafix/pkg/yow/bridge/api"
	yowprofile "github.com/trueforge-org/dexafix/pkg/yow/profile"
)

// origin is where a lookup logs in, unless the model has a factory host of its own.
const origin = "https://scalews.withings.net"

const wbs08Origin = "https://wbs08-ws.withings.net"

// lookupOrigins maps a model code to the factory host its lookup logs in to instead of origin.
var lookupOrigins = map[string]string{"WBS08": wbs08Origin}

func lookupOrigin(modelCode string) string {
	if o, ok := lookupOrigins[modelCode]; ok {
		return o
	}
	return origin
}

const (
	// maxReply bounds each reply of the login.
	maxReply = 1 << 20
	// maxToken bounds the one-time code and the session id.
	maxToken = 31
)

// timeout limits each request, and closeTimeout ending the session (variables so that tests can
// shorten them).
var (
	timeout      = 4 * time.Minute // the largest known image is over 20 MiB
	closeTimeout = 5 * time.Second
)

// pinFor gives the pins of a scale model and sleepPinFor those of a sleep mat (variables so that
// tests can pin images of their own).
var (
	pinFor      = yowprofile.FirmwareFor
	sleepPinFor = yowprofile.SleepFirmwareFor
)

// stockPin is the pinned stock image of a model.
type stockPin struct {
	model, url string
	stock      yowprofile.Image
}

// pinnedStock finds the pinned stock image of a scale or a sleep mat.
func pinnedStock(model string) (stockPin, bool) {
	if pin, ok := pinFor(model); ok {
		return stockPin{pin.Model, pin.StockURL, pin.Stock}, true
	}
	if pin, ok := sleepPinFor(model); ok {
		return stockPin{pin.Model, pin.StockURL, pin.Stock}, true
	}
	return stockPin{}, false
}

var (
	errAddress     = errors.New("refusing to connect to another address than Withings")
	errUnreachable = errors.New("could not reach Withings")
	errTooLarge    = errors.New("the reply of Withings is too large")
	// errCertificate is returned when Withings asks for a client certificate and none was given.
	// errCertificateRejected is returned when one was given and Withings still refused the handshake.
	errCertificate         = errors.New("Withings asks for a certificate that only the scale has; give the firmware address, or add the scale's client certificate in the admin page")
	errCertificateRejected = errors.New("Withings did not accept the given client certificate")
	errBadClientIdentity   = errors.New("the given client certificate and key do not form a valid pair")
)

// Worker runs the yow.firmware jobs.
type Worker struct {
	http *http.Client
	// base is the transport before the allow-list wrap (http.RoundTripper), kept so that a lookup that
	// needs a TLS client certificate can clone it with one added, per job, without changing the shared
	// client that every other job uses.
	base http.RoundTripper
}

// New returns a worker. A nil client is netguard.OutsideClient, which refuses private and metadata
// addresses. Whatever the client, the worker sends to the two hosts of Withings only, follows no
// redirect, keeps no cookies and limits each request in time.
func New(client *http.Client) *Worker {
	if client == nil {
		client = netguard.OutsideClient(timeout)
	}
	c := *client
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	c.Transport = allowed{next}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.Timeout, c.Jar = timeout, nil
	return &Worker{http: &c, base: next}
}

// clientFor returns the client a lookup should use: the shared one, or, when a client certificate and
// key are given or the model has its own root CA, a one-off client that presents them over TLS,
// built from a clone of the base transport. Only a cloneable *http.Transport base can be given a
// certificate or roots; a test double that replaces it is used unchanged, and no certificate is
// presented (the test checks that case itself).
func (w *Worker) clientFor(model, certPEM, keyPEM string) (client *http.Client, hasCert bool, err error) {
	var pair *tls.Certificate
	if certPEM != "" || keyPEM != "" {
		c, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
		if err != nil {
			return nil, false, runner.Permanent(errBadClientIdentity)
		}
		pair = &c
	}
	roots := rootsFor(model)
	if pair == nil && roots == nil {
		return w.http, false, nil
	}
	base, ok := w.base.(*http.Transport)
	if !ok {
		return w.http, false, nil
	}
	t := base.Clone()
	t.DisableKeepAlives = true    // a transport per job must not leave connections behind
	if t.TLSClientConfig == nil { // Clone has already copied one that is set
		t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if roots != nil {
		t.TLSClientConfig.RootCAs = roots
	}
	if pair != nil {
		t.TLSClientConfig.Certificates = []tls.Certificate{*pair}
	}
	c := *w.http
	c.Transport = allowed{t}
	return &c, pair != nil, nil
}

// allowed is the allow-list of scheme and host.
type allowed struct{ next http.RoundTripper }

func (a allowed) RoundTrip(r *http.Request) (*http.Response, error) {
	got := r.URL.Scheme + "://" + r.URL.Host
	switch got {
	case origin, "https://" + bridgeapi.FirmwareHost, "http://" + bridgeapi.FirmwareHost:
		return a.next.RoundTrip(r)
	}
	for _, o := range lookupOrigins {
		if got == o {
			return a.next.RoundTrip(r)
		}
	}
	return nil, errAddress
}

// Handlers returns the handler of the kind, for runner.Runner.Handle.
func (w *Worker) Handlers() map[string]runner.Handler {
	return map[string]runner.Handler{
		bridgeapi.KindFirmware: func(ctx context.Context, job *runner.Job) (any, error) {
			var p bridgeapi.FirmwarePayload
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return nil, runner.Permanent(errors.New("unreadable job"))
			}
			res, err := w.run(ctx, p)
			if ctx.Err() != nil {
				return nil, ctx.Err() // a cancelled job is not a failed one
			}
			if err != nil {
				return nil, err
			}
			return res, nil
		},
	}
}

func (w *Worker) run(ctx context.Context, p bridgeapi.FirmwarePayload) (bridgeapi.FirmwareResult, error) {
	var none bridgeapi.FirmwareResult
	res := bridgeapi.FirmwareResult{Offered: true, Model: p.Model}
	switch p.Mode {
	case bridgeapi.FirmwarePinned:
		pin, ok := pinnedStock(p.Model)
		if !ok {
			return none, runner.Permanent(errors.New("there is no pinned firmware for this model"))
		}
		u := must.Value(bridgeapi.ParseFirmwareURL(pin.url, "http", "https")) // a test holds the pins to the recipes
		image, source, err := w.download(ctx, u, true, pin.stock.Size)
		if err != nil {
			return none, err
		}
		if len(image) != pin.stock.Size || sum256(image) != pin.stock.SHA256 {
			return none, runner.Permanent(errors.New("the downloaded firmware is not the pinned one"))
		}
		res.Model, res.Version, res.Verified = pin.model, pin.stock.Version, bridgeapi.VerifiedPinned
		return filled(res, image, source), nil

	case bridgeapi.FirmwareLookup:
		if p.Identity == nil || p.Identity.Valid() != nil {
			return none, runner.Permanent(errors.New("invalid scale identity or firmware lookup values"))
		}
		address, hash, offered, err := w.lookup(ctx, *p.Identity, p.ClientCertPEM, p.ClientKeyPEM)
		if err != nil {
			return none, err
		}
		if !offered {
			return bridgeapi.FirmwareResult{Model: p.Model}, nil
		}
		u, err := bridgeapi.ParseFirmwareURL(address, "http", "https")
		if err != nil {
			return none, runner.Permanent(err)
		}
		image, source, err := w.download(ctx, u, true, bridgeapi.MaxFirmwareBytes)
		if err != nil {
			return none, err
		}
		got := sha1.Sum(image) // #nosec G401
		if hex.EncodeToString(got[:]) != hash {
			return none, runner.Permanent(errors.New("the downloaded firmware does not match the hash of Withings"))
		}
		res.Verified = bridgeapi.VerifiedSHA1
		return filled(res, image, source), nil

	case bridgeapi.FirmwareKnown:
		known := p.SHA256 != ""
		schemes, limit := []string{"https"}, bridgeapi.MaxFirmwareBytes
		if known {
			schemes, limit = append(schemes, "http"), min(p.Size, limit)
		}
		u, err := bridgeapi.ParseFirmwareURL(p.URL, schemes...)
		if err != nil {
			return none, runner.Permanent(err)
		}
		image, source, err := w.download(ctx, u, known, limit)
		if err != nil {
			return none, err
		}
		if known && (len(image) != p.Size || sum256(image) != p.SHA256) {
			return none, runner.Permanent(errors.New("the downloaded firmware is not the known one"))
		}
		res.Version, res.Verified = p.Version, bridgeapi.VerifiedNone
		if known {
			res.Verified = bridgeapi.VerifiedPinned
		}
		return filled(res, image, source), nil

	case bridgeapi.FirmwareURL:
		u, err := bridgeapi.ParseFirmwareURL(p.URL, "https")
		if err != nil {
			return none, runner.Permanent(err)
		}
		image, source, err := w.download(ctx, u, false, bridgeapi.MaxFirmwareBytes)
		if err != nil {
			return none, err
		}
		res.Verified = bridgeapi.VerifiedNone
		return filled(res, image, source), nil
	}
	return none, runner.Permanent(errors.New("unknown way to fetch firmware"))
}

func sum256(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func filled(res bridgeapi.FirmwareResult, image []byte, source string) bridgeapi.FirmwareResult {
	res.Image, res.Size, res.SHA256, res.SourceURL = image, len(image), sum256(image), source
	return res
}

// download gets the image at u, at most limit bytes, and says from which address. HTTPS is tried
// first; plain HTTP only when the hash is known beforehand, so that the caller can check the bytes.
func (w *Worker) download(ctx context.Context, u *url.URL, hashKnown bool, limit int) ([]byte, string, error) {
	target := *u
	target.Scheme = "https"
	image, err := w.get(ctx, target.String(), limit)
	if err != nil && hashKnown && !errors.Is(err, errTooLarge) && ctx.Err() == nil {
		target.Scheme = "http"
		image, err = w.get(ctx, target.String(), limit)
	}
	return image, target.String(), err
}

// get downloads one address. No error repeats the address or anything of the reply.
func (w *Worker) get(ctx context.Context, address string, limit int) ([]byte, error) {
	req := must.Value(http.NewRequestWithContext(ctx, http.MethodGet, address, nil)) // address comes from a parsed URL
	resp, err := w.http.Do(req)
	if err != nil {
		return nil, runner.Retryable(errUnreachable, 0)
	}
	defer resp.Body.Close()
	return readReply(resp, "the firmware download", limit)
}

// readReply checks the status of a reply and reads its body, at most limit bytes.
func readReply(resp *http.Response, what string, limit int) ([]byte, error) {
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("Withings answered %s with HTTP %d", what, resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			return nil, runner.Retryable(err, time.Duration(max(seconds, 0))*time.Second)
		}
		return nil, runner.Permanent(err)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, runner.Retryable(errUnreachable, 0)
	}
	if len(data) > limit {
		return nil, runner.Permanent(errTooLarge)
	}
	return data, nil
}

// lookup logs in to Withings as the scale and reads the firmware offer of the session reply. It keeps
// nothing else of the reply. When certPEM and keyPEM are given (yowprofile.Profile.
// RequiresClientCert, an administrator-supplied identity), they are presented as the TLS client
// certificate for every call of this lookup.
//
// yow:mirror server/ts/withings_protocol.ts#lookupWithingsFirmware
func (w *Worker) lookup(ctx context.Context, id bridgeapi.FirmwareIdentity, certPEM, keyPEM string) (address, sha string, offered bool, err error) {
	client, hasCert, err := w.clientFor(id.ModelCode, certPEM, keyPEM)
	if err != nil {
		return "", "", false, err
	}
	hexMAC, _ := yowprofile.CanonicalMAC(id.MAC) // checked by Valid
	hexMAC = strings.ToLower(hexMAC)
	mac := strings.Join([]string{hexMAC[0:2], hexMAC[2:4], hexMAC[4:6], hexMAC[6:8], hexMAC[8:10], hexMAC[10:12]}, ":")

	var challenge struct {
		Once string `json:"once"`
	}
	if err := w.call(ctx, client, hasCert, id, "once", url.Values{"action": {"get"}}, &challenge); err != nil {
		return "", "", false, err
	}
	if challenge.Once == "" || len(challenge.Once) > maxToken {
		return "", "", false, runner.Permanent(errors.New("the challenge of Withings is invalid"))
	}
	var session struct {
		SessionID string `json:"sessionid"`
		SYP       struct {
			BLC  *string `json:"blc"`
			SHA1 *string `json:"sha1"`
		} `json:"syp"`
	}
	if err := w.call(ctx, client, hasCert, id, "session", url.Values{
		"action": {"new"}, "auth": {mac}, "hash": {sum256([]byte(mac + ":" + id.Secret + ":" + challenge.Once))},
		"mfgid": {strconv.Itoa(id.ManufacturerID)}, "currentfw": {strconv.Itoa(id.CurrentFirmware)}, "batterylvl": {"100"},
		"duration": {"300"}, "wstarget": {"1"}, "enrich": {"t"}, "trademark": {"1"}, "network": {"1"}, "hashmethod": {"sha256"},
		"trigger": {"weather"}, "withaccids": {"1"}, "feature_mask": {"0"},
	}, &session); err != nil {
		return "", "", false, err
	}
	if session.SessionID != "" && len(session.SessionID) <= maxToken {
		defer w.close(ctx, client, hasCert, id, session.SessionID)
	}
	blc, hash := session.SYP.BLC, session.SYP.SHA1
	if blc == nil && hash == nil {
		return "", "", false, nil
	}
	if blc == nil || hash == nil {
		return "", "", false, runner.Permanent(errors.New("Withings returned an incomplete firmware offer"))
	}
	if b, err := hex.DecodeString(*hash); err != nil || len(b) != sha1.Size {
		return "", "", false, runner.Permanent(errors.New("Withings returned an incomplete firmware offer"))
	}
	return *blc, strings.ToLower(*hash), true, nil
}

// close ends the session at Withings. It is best effort, and also runs when the job was cancelled.
func (w *Worker) close(ctx context.Context, client *http.Client, hasCert bool, id bridgeapi.FirmwareIdentity, session string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	_, _ = w.post(ctx, client, hasCert, id, "session", url.Values{"action": {"delete"}, "sessionid": {session}})
}

// Withings' statuses for "too many requests".
const (
	statusTooMany    = 601
	statusTooManyAPI = 2555
)

// call posts a form and decodes the body of a reply with status 0 into out.
func (w *Worker) call(ctx context.Context, client *http.Client, hasCert bool, id bridgeapi.FirmwareIdentity, path string, form url.Values, out any) error {
	doc, err := w.post(ctx, client, hasCert, id, path, form)
	if err != nil {
		return err
	}
	var reply struct {
		Status *int            `json:"status"`
		Body   json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(doc, &reply); err != nil || reply.Status == nil {
		return runner.Permanent(fmt.Errorf("Withings returned unreadable data for %s", path))
	}
	if *reply.Status == statusTooMany || *reply.Status == statusTooManyAPI {
		return runner.Retryable(errors.New("Withings is busy"), 0)
	}
	if *reply.Status != 0 {
		hint := "if this model needs the certificate inside the scale, give the firmware address, or add the scale's client certificate in the admin page"
		return runner.Permanent(fmt.Errorf("Withings refused %s (status %d); %s", path, *reply.Status, hint))
	}
	if err := json.Unmarshal(reply.Body, out); err != nil {
		return runner.Permanent(fmt.Errorf("the %s reply of Withings has an unexpected form", path))
	}
	return nil
}

// post sends one form to Withings and returns the reply. No error holds anything of the request or
// the reply. hasCert says whether client already carries a presented client certificate, so a TLS
// certificate alert is reported as a rejection of that certificate rather than as one missing.
func (w *Worker) post(ctx context.Context, client *http.Client, hasCert bool, id bridgeapi.FirmwareIdentity, path string, form url.Values) ([]byte, error) {
	target := lookupOrigin(id.ModelCode) + "/" + path + "?" + url.Values{"appliver": {strconv.Itoa(id.CurrentFirmware)}, "appname": {id.ModelCode}, "apppfm": {"device"}}.Encode()
	req := must.Value(http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form.Encode()))) // a fixed address
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cache-Control", "no-store")
	resp, err := client.Do(req)
	if err != nil {
		// A TLS alert about a certificate comes from the server: it wants one from us, or refused the
		// one we gave.
		if s := err.Error(); strings.Contains(s, "remote error: tls:") && strings.Contains(s, "certificate") {
			if hasCert {
				return nil, runner.Permanent(errCertificateRejected)
			}
			return nil, runner.Permanent(errCertificate)
		}
		return nil, runner.Retryable(errUnreachable, 0)
	}
	defer resp.Body.Close()
	return readReply(resp, path, maxReply)
}
