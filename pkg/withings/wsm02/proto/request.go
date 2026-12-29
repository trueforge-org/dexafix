// Package matproto is the pure core of the protocol a Withings Sleep mat (WSM02) speaks to its host:
// routing and form parsing, the login hash, the upload parsers and the replies with their HTTP
// framing. It does no I/O and imports the standard library, pkg/withings/proto and pure packages
// only. No capture from a mat exists yet: the forms follow the 6201 research
// (docs/research/firmware-analysis/wsm02) and may need correcting once one does.
package matproto

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	scaleproto "github.com/trueforge-org/dexafix/pkg/withings/proto"
)

// Limits of what a mat may send.
const (
	// MaxBody is the largest request body, except on /maint.
	MaxBody = 128 * 1024
	// MaxCSVBody is the largest body of /maint: the CSV upload and the binary debug uploads.
	MaxCSVBody = 512 * 1024
	// MaxRows is the most minute rows one upload may hold (CSV or storewamhf).
	MaxRows = 10000
)

// The errors of this package. Their texts never hold what was sent.
var (
	ErrTooLarge  = errors.New("matproto: body too large")
	ErrRoute     = errors.New("matproto: not a mat route")
	ErrAction    = errors.New("matproto: unsupported action")
	ErrDuplicate = errors.New("matproto: repeated or conflicting field")
	ErrInvalid   = errors.New("matproto: invalid request")
)

func invalid(what string) error { return fmt.Errorf("%w: %s", ErrInvalid, what) }

// The paths of a mat. The firmware sends POST only.
const (
	PathOnce        = "/once"
	PathSession     = "/session"
	PathMaint       = "/maint"
	PathMeasure     = "/v2/measure"
	PathActivity    = "/v2/activity"
	PathEvent       = "/v2/event"
	PathAssociation = "/v2/association"
	PathDevice      = "/v2/device"
)

var routes = map[string]bool{
	PathOnce: true, PathSession: true, PathMaint: true, PathMeasure: true,
	PathActivity: true, PathEvent: true, PathAssociation: true, PathDevice: true,
}

// Match reports whether a request is one a mat makes. The gateway uses it to dispatch. Besides
// the POST routes it takes a GET or HEAD of a firmware image path /fw/<16 hex digits>.
func Match(method, path string) bool {
	if method == "POST" {
		return routes[path]
	}
	if method != "GET" && method != "HEAD" {
		return false
	}
	_, ok := firmwarePath(path)
	return ok
}

// BodyLimit is the largest body to read for a request path.
func BodyLimit(path string) int {
	if path == PathMaint {
		return MaxCSVBody
	}
	if _, ok := firmwarePath(path); ok {
		return 0
	}
	return MaxBody
}

// Kind is what a request asks for.
type Kind string

// The kinds of request.
const (
	KindOnce          Kind = "once"
	KindProbe         Kind = "probe"
	KindSessionNew    Kind = "session-new"
	KindSessionDelete Kind = "session-delete"
	KindSummary       Kind = "summary" // /maint source 1 type 1
	KindDetail        Kind = "detail"  // /maint source 1 type 4, the CSV
	// KindOther is every other /maint upload, binary ones too: acknowledge and drop.
	KindOther          Kind = "other"
	KindMeasure        Kind = "measure"
	KindActivityStore  Kind = "activity-store"
	KindActivityUpdate Kind = "activity-update"
	KindEvent          Kind = "event"
	KindAssociation    Kind = "association"
	KindDevice         Kind = "device"
)

// Login is the form of /session action=new.
type Login struct {
	// Auth is the MAC as sent (the hash is over this text); MAC is its normal form.
	Auth, MAC, Hash, HashMethod string
	// Firmware, Battery and MfgID are what the mat says about itself; nil when absent or unreadable.
	Firmware, Battery, MfgID *int64
}

// Request is a parsed request. A missing session id is not an error here: the server answers it as
// an unknown session.
type Request struct {
	Kind      Kind
	SessionID string
	Login     *Login // KindSessionNew only
	// MAC is the normal form of the "mac" of a summary or CSV upload, or "".
	MAC string
	// UserID is the "userid" of a measure upload.
	UserID *int64
	// Payload is "data" of a summary or CSV upload and "measuregrps" of a measure upload.
	Payload string
	// Source and Type are those of /maint (0 when absent).
	Source, Type int
	// Form is the query and the body merged; a binary upload has the query only.
	Form scaleproto.Form
	// Binary is the body of a binary upload.
	Binary []byte
}

// once are the keys that may appear only once across the query and the body.
var once = []string{"auth", "hash", "sessionid", "action"}

// Parse reads a request. query is without "?"; sessionHeader is the Session-Id header, which only a
// binary /maint upload uses.
func Parse(method, path, query, sessionHeader string, body []byte) (*Request, error) {
	if !Match(method, path) {
		return nil, ErrRoute
	}
	if len(body) > BodyLimit(path) {
		return nil, ErrTooLarge
	}
	// The lenient form parser of the scales; its own size limit is for the body argument only, so
	// everything goes in as the query (a CSV may be larger than a scale's body).
	form, _ := scaleproto.ParseForm(query, nil)
	binary := path == PathMaint && strings.EqualFold(form.Get("format"), "bin")
	if !binary {
		form, _ = scaleproto.ParseForm(query+"&"+string(body), nil)
	}
	for _, k := range once {
		if len(form.GetAll(k)) > 1 {
			return nil, ErrDuplicate
		}
	}
	r := &Request{Form: form, SessionID: form.Get("sessionid")}
	if binary {
		if sessionHeader != "" {
			if form.Has("sessionid") {
				return nil, ErrDuplicate
			}
			r.SessionID = sessionHeader
		}
		r.Binary = body
	}
	action := form.Get("action")
	switch path {
	case PathOnce:
		switch action {
		case "get":
			r.Kind = KindOnce
		case "probe":
			r.Kind = KindProbe
		}
	case PathSession:
		switch action {
		case "new":
			r.Kind = KindSessionNew
			l, err := parseLogin(form)
			if err != nil {
				return nil, err
			}
			r.Login = l
		case "delete":
			r.Kind = KindSessionDelete
		}
	case PathMaint:
		if action == "store" {
			if err := r.maint(len(body)); err != nil {
				return nil, err
			}
		}
	case PathMeasure:
		if action == "storewamhf" {
			r.Kind, r.Payload = KindMeasure, form.Get("measuregrps")
			id, err := optInt(form, "userid")
			if err != nil {
				return nil, err
			}
			r.UserID = id
		}
	case PathActivity:
		switch action {
		case "store":
			r.Kind = KindActivityStore
		case "update":
			r.Kind = KindActivityUpdate
		}
	case PathEvent:
		if action == "fire" {
			r.Kind = KindEvent
		}
	case PathAssociation:
		r.Kind = KindAssociation
	case PathDevice:
		r.Kind = KindDevice
	}
	if r.Kind == "" {
		return nil, ErrAction
	}
	return r, nil
}

func (r *Request) maint(size int) error {
	r.Kind = KindOther
	check := func(key string, dst *int) error {
		v, err := optInt(r.Form, key)
		if err != nil {
			return err
		}
		if v != nil {
			*dst = int(*v)
		}
		return nil
	}
	if err := check("source", &r.Source); err != nil {
		return err
	}
	if err := check("type", &r.Type); err != nil {
		return err
	}
	if r.Form.Get("format") != "" || r.Source != 1 {
		if size > MaxBody {
			return ErrTooLarge
		}
		return nil
	}
	switch r.Type {
	case 1:
		if size > MaxBody {
			return ErrTooLarge
		}
		r.Kind = KindSummary
	case 4:
		r.Kind = KindDetail
	default:
		if size > MaxBody {
			return ErrTooLarge
		}
		return nil
	}
	r.Payload = r.Form.Get("data")
	if mac := r.Form.Get("mac"); mac != "" {
		m, ok := NormalizeMAC(mac)
		if !ok {
			return invalid("mac")
		}
		r.MAC = m
	}
	return nil
}

func parseLogin(f scaleproto.Form) (*Login, error) {
	l := &Login{Auth: f.Get("auth"), Hash: f.Get("hash"), HashMethod: f.Get("hashmethod")}
	mac, ok := NormalizeMAC(l.Auth)
	if !ok {
		return nil, invalid("auth")
	}
	l.MAC = mac
	if strings.TrimSpace(l.Hash) == "" {
		return nil, invalid("hash")
	}
	// What the mat says about itself is information only: an odd value does not refuse the login.
	l.Firmware, _ = optInt(f, "currentfw")
	l.Battery, _ = optInt(f, "batterylvl")
	l.MfgID, _ = optInt(f, "mfgid")
	return l, nil
}

// optInt reads an optional whole number of the form; an absent or empty one is nil.
func optInt(f scaleproto.Form, key string) (*int64, error) {
	s := f.Get(key)
	if s == "" {
		return nil, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil, invalid(key)
	}
	return &n, nil
}
