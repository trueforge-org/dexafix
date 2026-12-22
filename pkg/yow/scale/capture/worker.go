// Package scalecapture is the yow-capture worker: it reads once, from Withings, the settings and the
// people a scale had there, with the scale's own login, as YOW does. It is read-only at Withings (a
// login, two display requests and the end of the session), talks to Withings' origin only, over
// verified HTTPS, and has no database. Each job brings the scale's device secret, which is used for
// that job only and is never logged or put in an error. The backend checks the result
// (pkg/yow/scale/capturecheck) and decides what to store.
package scalecapture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/trueforge-org/dexafix/pkg/shared/netguard"
	"github.com/trueforge-org/dexafix/pkg/workers/runner"
	yowcommon "github.com/trueforge-org/dexafix/pkg/yow/common"
	scaleapi "github.com/trueforge-org/dexafix/pkg/yow/scale/api"
	scaleproto "github.com/trueforge-org/dexafix/pkg/yow/scale/proto"
)

// Origin is the only address the worker talks to.
//
// yow:mirror server/ts/withings_capture.ts#WITHINGS_ORIGIN
const Origin = "https://scalews.withings.net"

const (
	// maxReply bounds each reply of Withings.
	maxReply = 1 << 20
	// maxToken bounds the one-time code and the session id.
	maxToken = 31
)

// The time limits (variables so that tests can shorten them): of a whole capture, and of ending the
// session afterwards.
var (
	timeout      = 30 * time.Second
	closeTimeout = 5 * time.Second
)

var (
	errOrigin      = errors.New("refusing to connect to another address than Withings")
	errUnreachable = errors.New("could not reach Withings")
)

// Worker runs the yow.capture jobs.
type Worker struct {
	http *http.Client
	now  func() time.Time
}

// New returns a worker. A nil client is netguard.OutsideClient, which refuses private and metadata
// addresses. Whatever the client, the worker sends to Origin only, follows no redirect, keeps no
// cookies and limits each request in time.
func New(client *http.Client) *Worker {
	if client == nil {
		client = netguard.OutsideClient(timeout)
	}
	c := *client
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	c.Transport = originOnly{next}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.Timeout, c.Jar = timeout, nil
	return &Worker{http: &c, now: time.Now}
}

// originOnly is the allow-list: one scheme and host.
type originOnly struct{ next http.RoundTripper }

func (o originOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme+"://"+r.URL.Host != Origin {
		return nil, errOrigin
	}
	return o.next.RoundTrip(r)
}

// Handlers returns the handler of the kind, for runner.Runner.Handle.
func (w *Worker) Handlers() map[string]runner.Handler {
	return map[string]runner.Handler{
		scaleapi.KindCapture: func(ctx context.Context, job *runner.Job) (any, error) {
			var p scaleapi.CapturePayload
			if err := json.Unmarshal(job.Payload, &p); err != nil {
				return nil, runner.Permanent(errors.New("unreadable job"))
			}
			res, err := w.capture(ctx, p)
			if err != nil {
				return nil, err
			}
			return res, nil
		},
	}
}

// identity is how a session names the model to Withings.
type identity struct {
	app      string
	firmware int
}

// capture logs in to Withings as the scale and reads what it had there.
//
// yow:mirror server/ts/withings_protocol.ts#captureWithingsSession
func (w *Worker) capture(job context.Context, p scaleapi.CapturePayload) (scaleapi.CaptureResult, error) {
	var none scaleapi.CaptureResult
	hex, ok := yowcommon.CanonicalMAC(p.MAC)
	if !ok || p.Secret == "" {
		return none, runner.Permanent(errors.New("the scale's address or secret is missing"))
	}
	if p.CurrentFW < 1 || p.CurrentFW > 0xffff {
		return none, runner.Permanent(errors.New("invalid firmware version"))
	}
	hex = strings.ToLower(hex)
	mac := strings.Join([]string{hex[0:2], hex[2:4], hex[4:6], hex[6:8], hex[8:10], hex[10:12]}, ":")
	// Every model but the WBS04 identifies itself as the WBS06 (YOW's compatibility exchange).
	id := identity{"WBS06", p.CurrentFW}
	if p.Model == "WBS04" {
		id.app = "WBS04"
	}
	ctx, cancel := context.WithTimeout(job, timeout)
	defer cancel()
	// fail keeps a cancelled job apart from a failure.
	fail := func(err error) (scaleapi.CaptureResult, error) {
		if job.Err() != nil {
			return none, job.Err()
		}
		return none, err
	}

	var challenge struct {
		Once string `json:"once"`
	}
	if err := w.read(ctx, id, "once", url.Values{"action": {"get"}}, &challenge); err != nil {
		return fail(err)
	}
	if challenge.Once == "" || len(challenge.Once) > maxToken {
		return none, runner.Permanent(errors.New("the challenge of Withings is invalid"))
	}
	// The vendor exchange is SHA-256 for every model, also those that log in to us with MD5.
	sha, _ := yowcommon.Lookup("WBS06")
	var session struct {
		SessionID string          `json:"sessionid"`
		Ctp       json.RawMessage `json:"ctp"`
		Ind       json.RawMessage `json:"ind"`
		SP        struct {
			Users json.RawMessage `json:"users"`
		} `json:"sp"`
	}
	err := w.read(ctx, id, "session", url.Values{
		"action": {"new"}, "auth": {mac}, "hash": {scaleproto.LoginHash(sha, mac, p.Secret, challenge.Once)},
		"mfgid": {"0"}, "currentfw": {strconv.Itoa(p.CurrentFW)}, "batterylvl": {"100"}, "duration": {"300"},
		"wstarget": {"1"}, "enrich": {"t"}, "trademark": {"1"}, "network": {"1"}, "hashmethod": {"sha256"},
		"trigger": {"weather"}, "withaccids": {"1"}, "feature_mask": {"0"},
	}, &session)
	if err != nil {
		return fail(err)
	}
	if session.SessionID == "" || len(session.SessionID) > maxToken {
		return none, runner.Permanent(errors.New("the session of Withings is invalid"))
	}
	defer w.close(job, id, session.SessionID)

	res := scaleapi.CaptureResult{Ctp: session.Ctp, Ind: session.Ind, Users: session.SP.Users}
	// A display request that fails must not lose the people already read: it is left out.
	res.Screen = w.display(ctx, id, "v2/screen", url.Values{"short": {"1"}, "action": {"getbydeviceid"}, "sessionid": {session.SessionID}})
	res.Summary = w.display(ctx, id, "v2/summary", url.Values{"action": {"getforscale"}, "sessionid": {session.SessionID}})
	if job.Err() != nil {
		return none, job.Err()
	}
	res.CapturedAt = w.now().UTC()
	return res, nil
}

// display is one display reply, compacted, or nil when it could not be fetched.
func (w *Worker) display(ctx context.Context, id identity, path string, form url.Values) json.RawMessage {
	doc, err := w.post(ctx, id, path, form)
	if err != nil {
		return nil
	}
	if _, err := replyBody(path, doc); err != nil {
		return nil
	}
	var b bytes.Buffer
	_ = json.Compact(&b, doc) // replyBody read it as JSON
	return b.Bytes()
}

// close ends the session at Withings. It is best effort, and also runs when the job was cancelled.
func (w *Worker) close(ctx context.Context, id identity, session string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	_, _ = w.post(ctx, id, "session", url.Values{"action": {"delete"}, "sessionid": {session}})
}

// read posts a request and decodes the body of the reply into out.
func (w *Worker) read(ctx context.Context, id identity, path string, form url.Values, out any) error {
	doc, err := w.post(ctx, id, path, form)
	if err != nil {
		return err
	}
	body, err := replyBody(path, doc)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return runner.Permanent(fmt.Errorf("the %s reply of Withings has an unexpected form", path))
	}
	return nil
}

// Withings' statuses for "too many requests".
const (
	statusTooMany    = 601
	statusTooManyAPI = 2555
)

// replyBody checks a reply of Withings: status 0 and a body that is an object or a list.
//
// yow:mirror server/ts/withings_capture.ts#withingsPost
func replyBody(path string, doc []byte) (json.RawMessage, error) {
	var reply struct {
		Status *int            `json:"status"`
		Body   json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(doc, &reply); err != nil {
		return nil, fmt.Errorf("Withings returned unreadable data for %s", path)
	}
	switch {
	case reply.Status != nil && (*reply.Status == statusTooMany || *reply.Status == statusTooManyAPI):
		return nil, runner.Retryable(errors.New("Withings is busy"), 0)
	case reply.Status == nil || *reply.Status != 0 || len(reply.Body) == 0 || (reply.Body[0] != '{' && reply.Body[0] != '['):
		status := "none"
		if reply.Status != nil {
			status = strconv.Itoa(*reply.Status)
		}
		return nil, runner.Permanent(fmt.Errorf("Withings refused %s (status %s)", path, status))
	}
	return reply.Body, nil
}

// post sends one form to Withings and returns the reply, at most maxReply bytes. No error holds
// anything of the request or the reply.
//
// yow:mirror server/ts/withings_capture.ts#withingsPost
func (w *Worker) post(ctx context.Context, id identity, path string, form url.Values) ([]byte, error) {
	target := Origin + "/" + path + "?" + url.Values{"appliver": {strconv.Itoa(id.firmware)}, "appname": {id.app}, "apppfm": {"device"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, runner.Permanent(errors.New("could not make the request to Withings"))
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cache-Control", "no-store")
	resp, err := w.http.Do(req)
	if err != nil {
		return nil, runner.Retryable(errUnreachable, 0)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("Withings answered %s with HTTP %d", path, resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			return nil, runner.Retryable(err, time.Duration(max(seconds, 0))*time.Second)
		}
		return nil, runner.Permanent(err)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return nil, runner.Retryable(errUnreachable, 0)
	}
	if len(data) > maxReply {
		return nil, runner.Permanent(errors.New("the reply of Withings is too large"))
	}
	return data, nil
}
