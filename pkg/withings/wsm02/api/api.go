// Package matapi is the contract between the YOW gateway (serve yow) and the api process for the
// Withings Sleep mat (WSM02): the DTOs, the path under yowapi.Prefix and a client. The gateway
// parses a mat's request (matproto) and decides nothing about it; the api answers with the status,
// the JSON body and the command headers that the mat gets.
//
// Routes (the api answers them behind the yow secret only):
//
//	POST /internal/v1/yow/wsm02/request    Request -> Response
//	POST /internal/v1/yow/wsm02/fw         FirmwareRequest -> FirmwareResponse
//	POST /internal/v1/yow/wsm02/live       LiveFrame -> {"ok":true}
//
// The gateway's WSM02 settings are part of the gateway config (GET /internal/v1/yow/config, see
// Config). A reply other than HTTP 200 is a failure of the link or of the api, never an answer to a
// mat: the gateway answers the mat 503 then. The package imports the standard library, pkg/shared
// and matproto (with the form type of the scales' protocol) only.
package matapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/trueforge-org/dexafix/pkg/shared/apiclient"
	"github.com/trueforge-org/dexafix/pkg/shared/must"
	"github.com/trueforge-org/dexafix/pkg/shared/yowapi"
	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
	matproto "github.com/trueforge-org/dexafix/pkg/withings/wsm02/proto"
)

// PathRequest is the endpoint of the gateway's door for a mat's request, on the api's internal listener.
const PathRequest = yowapi.Prefix + "/wsm02/request"

// HeaderRequestID carries the id the gateway made for the request, to the api.
const HeaderRequestID = "X-Dexafix-Request-Id"

// MaxRequest is the largest Request as JSON that the api has to accept: the largest mat body
// (matproto.MaxCSVBody) with the worst JSON escaping, and room for the rest.
const MaxRequest = 4 << 20

// maxAnswer bounds what the client reads from the api.
const maxAnswer = 1 << 20

// Config is the WSM02 part of the gateway config. An api that does not send it means off.
type Config struct {
	// Enabled is the WSM02 setting. Off: the gateway answers 404 on Host.
	Enabled bool `json:"enabled"`
	// Host is the wsm02_host setting, the mats' own host name. Empty: no request is a mat's.
	Host string `json:"host,omitempty"`
}

// Field is one field of the merged query and form of a request. A key may repeat.
type Field struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Login is matproto.Login: the form of /session action=new.
type Login struct {
	Auth       string `json:"auth"`
	MAC        string `json:"mac"`
	Hash       string `json:"hash"`
	HashMethod string `json:"hash_method,omitempty"`
	Firmware   *int64 `json:"firmware,omitempty"`
	Battery    *int64 `json:"battery,omitempty"`
	MfgID      *int64 `json:"mfg_id,omitempty"`
}

// Request is one mat request, parsed by the gateway (see matproto.Request), and who sent it.
type Request struct {
	// Route is the path: "/once", "/session", "/maint", "/v2/measure", ...
	Route     string        `json:"route"`
	Kind      matproto.Kind `json:"kind"`
	SessionID string        `json:"session_id,omitempty"`
	Login     *Login        `json:"login,omitempty"`
	// MAC is that of a summary or CSV upload in its normal form, UserID the "userid" of a measure upload.
	MAC    string `json:"mac,omitempty"`
	UserID *int64 `json:"user_id,omitempty"`
	// Payload is "data" of a summary or CSV upload and "measuregrps" of a measure upload.
	Payload string `json:"payload,omitempty"`
	Source  int    `json:"source,omitempty"`
	Type    int    `json:"type,omitempty"`
	// Fields are the other fields, in order: not the session id, the login fields or what is in Payload.
	Fields []Field `json:"fields,omitempty"`
	// Binary is the body of a binary /maint upload.
	Binary []byte `json:"binary,omitempty"`
	// ClientAddr is the mat's address after the trusted proxies were settled, Host the Host header
	// (after the same) and TLS whether the mat used HTTPS.
	ClientAddr string `json:"client_addr"`
	Host       string `json:"host"`
	TLS        bool   `json:"tls"`
}

// FromProto makes the DTO of a parsed request. The caller fills in ClientAddr, Host and TLS.
func FromProto(route string, p *matproto.Request) Request {
	r := Request{Route: route, Kind: p.Kind, SessionID: p.SessionID, MAC: p.MAC, UserID: p.UserID,
		Payload: p.Payload, Source: p.Source, Type: p.Type, Binary: p.Binary}
	if p.Login != nil {
		l := Login(*p.Login)
		r.Login = &l
	}
	skip := map[string]bool{"sessionid": true, "auth": true, "hash": true, "hashmethod": true}
	switch p.Kind {
	case matproto.KindSummary, matproto.KindDetail:
		skip["data"] = true
	case matproto.KindMeasure:
		skip["measuregrps"] = true
	}
	for _, k := range p.Form.Keys() {
		if skip[k] {
			continue
		}
		for _, v := range p.Form.GetAll(k) {
			r.Fields = append(r.Fields, Field{Key: k, Value: v})
		}
	}
	return r
}

// Proto is the request as matproto's parsers (ParseActivity, ParseEvent, ...) take it. Its Form holds
// Fields only.
func (r Request) Proto() *matproto.Request {
	pairs := make([]string, len(r.Fields))
	for i, f := range r.Fields {
		pairs[i] = url.QueryEscape(f.Key) + "=" + url.QueryEscape(f.Value)
	}
	form, _ := scaleproto.ParseForm(strings.Join(pairs, "&"), nil) // only a body has a size limit
	p := &matproto.Request{Kind: r.Kind, SessionID: r.SessionID, MAC: r.MAC, UserID: r.UserID,
		Payload: r.Payload, Source: r.Source, Type: r.Type, Binary: r.Binary, Form: form}
	if r.Login != nil {
		l := matproto.Login(*r.Login)
		p.Login = &l
	}
	return p
}

// Response is the api's answer: the HTTP status, the JSON body exactly as the mat gets it (built
// with matproto) and the command headers (X-Yow-*). The gateway adds the framing (matproto.Frame).
type Response struct {
	Status  int               `json:"status"`
	Body    []byte            `json:"body"`
	Headers []matproto.Header `json:"headers,omitempty"`
	// Controls are authenticated calibration control packets for the gateway to send over UDP to
	// the mat's live address after it framed this TLS reply. They are not sent to the mat over HTTP.
	Controls []Control `json:"controls,omitempty"`
	// LiveSeconds asks the gateway to keep the live stream this reply arms open for longer than its
	// default, for a guided calibration. The gateway bounds it.
	LiveSeconds int `json:"live_seconds,omitempty"`
}

// ErrUnavailable is returned when the api cannot be reached or does not answer with a Response.
var ErrUnavailable = errors.New("the api is not available")

// Client calls the gateway's door. It is safe for concurrent use.
type Client struct {
	base   *url.URL
	hc     *http.Client
	secret string
}

// New returns a client for the api at base (http://api:8081). hc may be nil (a plain HTTP client).
func New(base string, hc *http.Client, secret string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("backend URL %q: use the form http://host:port", base)
	}
	if hc == nil {
		hc = apiclient.HTTPClient(nil)
	}
	return &Client{base: u, hc: hc, secret: secret}, nil
}

// InProcess is a client for a handler in the same process (the api's InternalHandler).
func InProcess(h http.Handler, secret string) *Client {
	c, _ := New("http://backend.internal", &http.Client{Transport: apiclient.InProcess(h)}, secret) // the address is fixed and valid
	return c
}

// Call passes one mat request to the api. requestID goes in HeaderRequestID.
func (c *Client) Call(ctx context.Context, requestID string, in Request) (Response, error) {
	body := bytes.NewReader(must.Value(json.Marshal(in)))                                                  // a DTO of this package always marshals
	req := must.Value(http.NewRequestWithContext(ctx, http.MethodPost, c.base.String()+PathRequest, body)) // a fixed method and a checked URL
	req.Header.Set(yowapi.HeaderYow, c.secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderRequestID, requestID)
	var out Response
	resp, err := c.hc.Do(req)
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&out); err != nil {
		return Response{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return out, nil
}
