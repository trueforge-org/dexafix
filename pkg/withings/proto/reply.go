package scaleproto

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	devicemodel "github.com/trueforge-org/dexafix/pkg/withings/model"
)

// The texts of YOW's error replies, which a scale shows in no way but which tests and logs match.
const (
	TextAuthFailed       = "session authentication failed"
	TextInvalidSession   = "invalid session"
	TextUnsupportedAct   = "unsupported action"
	TextInvalidMeasure   = "invalid measurement payload"
	TextInvalidEvent     = "invalid event payload"
	TextBodyTooLarge     = "body too large"
	TextTooManyCodes     = "too many challenges"
	TextCodeCapacity     = "challenge capacity reached"
	TextNotConfigured    = "scale settings or display fixtures not configured"
	TextRosterBaseline   = "roster baseline mismatch"
	TextTimeZone         = "scale time zone not configured"
	TextHostRefused      = "Unrecognized Host header"
	TextNotFound         = "Not Found"
	TextRequestTooLarge  = "Request too large"
	contentTypeJSON      = "application/json"
	contentTypePlainText = "text/plain"
)

// Reply is an HTTP status and the body to send with it.
type Reply struct {
	Status int
	Body   []byte
}

// asciiJSON marshals v as compact JSON with every non-ASCII character escaped as \uXXXX, and without
// escaping <, > and &, as JSON.stringify and Python's json.dumps(ensure_ascii=True) write it.
func asciiJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v) // only strings, numbers and our own types are encoded
	raw := bytes.TrimRight(buf.Bytes(), "\n")
	var out strings.Builder
	for _, r := range string(raw) {
		switch {
		case r < 0x80:
			out.WriteRune(r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			out.WriteString(u4(hi) + u4(lo))
		default:
			out.WriteString(u4(r))
		}
	}
	return []byte(out.String())
}

func u4(r rune) string {
	s := strconv.FormatInt(int64(r), 16)
	return `\u` + strings.Repeat("0", 4-len(s)) + s
}

func jsonString(s string) string { return string(asciiJSON(s)) }

// reply encodes a payload for a model: compact ASCII JSON, with a trailing newline where the model's
// capture tool has one.
func reply(m devicemodel.Model, status int, v any) Reply {
	b := asciiJSON(v)
	if m.TrailingNewline {
		b = append(b, '\n')
	}
	return Reply{Status: status, Body: b}
}

type envelope struct {
	Status int `json:"status"`
	Body   any `json:"body,omitempty"`
}

type bareOK struct {
	Status int `json:"status"`
}

func ok(m devicemodel.Model) Reply { return reply(m, 200, bareOK{}) }

func withBody(m devicemodel.Model, body any) Reply { return reply(m, 200, envelope{Body: body}) }

// ErrorReply is {"status":<status>,"error":"<text>"} with the same HTTP status (400, 403, 404, 429
// or 503).
func ErrorReply(m devicemodel.Model, status int, text string) Reply {
	return reply(m, status, struct {
		Status int    `json:"status"`
		Error  string `json:"error"`
	}{status, text})
}

// BareErrorReply is {"error":"<text>"}, which YOW sends for a too large body (413) and for too many
// codes (429): no "status" member.
func BareErrorReply(m devicemodel.Model, status int, text string) Reply {
	return reply(m, status, struct {
		Error string `json:"error"`
	}{text})
}

// OnceReply is the reply of /once action=get. The model is not known yet, so no newline.
func OnceReply(once string) Reply {
	return withBody(devicemodel.Model{}, struct {
		Once string `json:"once"`
	}{once})
}

// ProbeReply is the reply of /once action=probe: the scale checks reachability during Wi-Fi setup.
func ProbeReply() Reply { return ok(devicemodel.Model{}) }

// SessionInput is what a session reply is built from.
type SessionInput struct {
	SessionID string
	// UTC is the server clock (syp.utc).
	UTC int64
	// CTP is the time-zone triplet; nil leaves "ctp" out.
	CTP *CTP
	// Users are the roster entries; nil leaves "sp" out, an empty slice sends {"users":[]}.
	Users []RosterEntry
	// FeatureMask, BetaWS, TempCode and WeightCode fill "ind" (the last two only on models with the
	// full shape).
	FeatureMask, BetaWS, TempCode, WeightCode int64
	// Setup adds "imt", "f" and "g" to "ind"; nil leaves them out.
	Setup *devicemodel.SetupSettings
}

type sessionBody struct {
	SessionID string `json:"sessionid"`
	Syp       struct {
		UTC int64 `json:"utc"`
	} `json:"syp"`
	CTP *CTP `json:"ctp,omitempty"`
	Ind *struct {
		STP int    `json:"stp"`
		FM  int64  `json:"fm"`
		WS  int64  `json:"ws"`
		TMP *int64 `json:"tmp,omitempty"`
		W   *int64 `json:"w,omitempty"`
		IMT *int64 `json:"imt,omitempty"`
		F   *int64 `json:"f,omitempty"`
		G   *int64 `json:"g,omitempty"`
	} `json:"ind,omitempty"`
	SP *struct {
		Users []RosterEntry `json:"users"`
	} `json:"sp,omitempty"`
}

// SessionReply is the reply of /session action=new (design 6.3): sessionid, syp, ctp, ind per the
// model's shape, and sp.
func SessionReply(m devicemodel.Model, in SessionInput) Reply {
	var b sessionBody
	b.SessionID = in.SessionID
	b.Syp.UTC = in.UTC
	b.CTP = in.CTP
	if m.Ind != devicemodel.IndNone {
		b.Ind = &struct {
			STP int    `json:"stp"`
			FM  int64  `json:"fm"`
			WS  int64  `json:"ws"`
			TMP *int64 `json:"tmp,omitempty"`
			W   *int64 `json:"w,omitempty"`
			IMT *int64 `json:"imt,omitempty"`
			F   *int64 `json:"f,omitempty"`
			G   *int64 `json:"g,omitempty"`
		}{FM: in.FeatureMask, WS: in.BetaWS}
		if m.Ind == devicemodel.IndFull {
			b.Ind.TMP, b.Ind.W = &in.TempCode, &in.WeightCode
		}
		if in.Setup != nil {
			b.Ind.IMT, b.Ind.F, b.Ind.G = &in.Setup.IMT, &in.Setup.F, &in.Setup.G
		}
	}
	if in.Users != nil {
		b.SP = &struct {
			Users []RosterEntry `json:"users"`
		}{in.Users}
	}
	return withBody(m, b)
}

// DeleteReply is the reply of /session action=delete.
func DeleteReply(m devicemodel.Model) Reply { return ok(m) }

// SessionState says what the backend holds for a scale that is logging in.
type SessionState struct {
	SettingsReady     bool
	HasScreenFixture  bool
	HasSummaryFixture bool
}

// SessionRefusal is the 503 for a session the scale cannot complete: a Bluetooth-era model whose
// settings were not imported, or a WBS06 without its captured screen and summary replies.
//
// yow:mirror server/ts/scale_api.ts#newSession
func SessionRefusal(m devicemodel.Model, s SessionState) (Reply, bool) {
	if m.Classic() {
		return Reply{}, false
	}
	if !s.SettingsReady || (m.ReplaysFixtures && (!s.HasScreenFixture || !s.HasSummaryFixture)) {
		return ErrorReply(m, 503, TextNotConfigured), true
	}
	return Reply{}, false
}

// MeasureReply is the reply of /measure action=batchstore, sent only after the readings are stored.
// The classic models get an update list with no groups.
func MeasureReply(m devicemodel.Model, now int64) Reply {
	if !m.ClassicGates {
		return ok(m)
	}
	type update struct {
		UpdateTime int64 `json:"updatetime"`
		Groups     []int `json:"measuregrps"`
	}
	return withBody(m, []update{{now, []int{}}})
}

// StoreReply is the reply of /measure action=store: a persisted, nonzero group id, in the one-group
// shape the device checks ("measuregrps"). A reply with a zero or missing grpid is tolerated once,
// then the device deletes the recording on a second one in a row: StoreReply is never called with
// one.
func StoreReply(m devicemodel.Model, grpid int64) Reply {
	type group struct {
		GrpID int64 `json:"grpid"`
	}
	return withBody(m, struct {
		Groups []group `json:"measuregrps"`
	}{[]group{{grpid}}})
}

// FeatureReply returns the configured features of each person. This mapping is a best reading of
// the research and has not been verified on hardware.
func FeatureReply(m devicemodel.Model, users []RosterUser) Reply {
	type feature struct {
		ID     int  `json:"id"`
		Active bool `json:"active"`
	}
	type userFeatures struct {
		UserID     int64     `json:"userid"`
		FeatureIDs []feature `json:"featureids"`
	}
	list := make([]userFeatures, 0, len(users))
	if m.Features {
		for _, u := range users {
			fs := []feature{}
			for _, id := range FeatureIDs(u) {
				fs = append(fs, feature{id, true})
			}
			list = append(list, userFeatures{u.ID, fs})
		}
	}
	return withBody(m, struct {
		DeviceFeatures []int          `json:"device_features"`
		UserFeatures   []userFeatures `json:"user_features"`
	}{[]int{}, list})
}

// FeatureIDs is the active feature list for a WBS08 user's saved options.
func FeatureIDs(u RosterUser) []int {
	ids, _ := ScreenIDs(u.CS)
	var out []int
	if has(ids, devicemodel.ScreenECG) {
		out = append(out, devicemodel.FeatureECG)
	}
	if u.Pacemaker {
		out = append(out, devicemodel.FeaturePacemaker)
	}
	if u.BodyType == BodyAthlete {
		out = append(out, devicemodel.FeatureAthlete)
	}
	if has(ids, 19) || has(ids, 23) {
		out = append(out, devicemodel.FeatureNerveResponse)
	}
	return out
}

// EventReply is the reply of /v2/event action=fire (and of any other call that only needs "ok").
func EventReply(m devicemodel.Model) Reply { return ok(m) }

type screenEntry struct {
	ID    int `json:"id"`
	Src   int `json:"src"`
	Embid int `json:"embid"`
	Rk    int `json:"rk"`
}

// ScreenReply is the reply of /v2/screen action=getbydeviceid. Models that build their screens from
// the roster get one list per person ("2" when the list is missing or malformed, nothing when the
// person turned every screen off); the others replay the captured reply (503 when there is none).
//
// yow:mirror server/ts/scale_api.ts#fixture
func ScreenReply(m devicemodel.Model, users []RosterEntry, captured []byte) Reply {
	if !m.ScreensFromRoster() {
		return replay(m, captured, "screen fixture not configured")
	}
	type userScreens struct {
		UserID  int64         `json:"userid"`
		Screens []screenEntry `json:"screens"`
	}
	list := make([]userScreens, 0, len(users))
	for _, u := range users {
		ids, ok := ScreenIDs(u.CS)
		if !ok {
			ids = []int{2}
		}
		screens := make([]screenEntry, len(ids))
		for i, id := range ids {
			screens[i] = screenEntry{id, 1, id, i + 1}
		}
		list = append(list, userScreens{u.ID, screens})
	}
	return withBody(m, struct {
		Device []int         `json:"device"`
		User   []userScreens `json:"user"`
	}{[]int{}, list})
}

func replay(m devicemodel.Model, captured []byte, missing string) Reply {
	if len(captured) == 0 {
		return ErrorReply(m, 503, missing)
	}
	return Reply{Status: 200, Body: append([]byte(nil), captured...)}
}

// SummaryReply is the reply of /v2/summary action=getforscale: an empty list, except on the WBS06,
// which replays its captured reply (503 when there is none).
func SummaryReply(m devicemodel.Model, captured []byte) Reply {
	if m.ScreensFromRoster() || m.ClassicGates {
		return withBody(m, []int{})
	}
	return replay(m, captured, "summary fixture not configured")
}

// WeatherReply is the reply of /v2/weather action=getforecast: no forecast. It is {} on the WBS13
// and WBS04 and {"series":[]} on the others.
func WeatherReply(m devicemodel.Model) Reply {
	series := struct {
		Series []int `json:"series"`
	}{[]int{}}
	if m.ScreensFromRoster() && !devicemodel.IsBodyPlus(m.Name) {
		return withBody(m, struct{}{})
	}
	return withBody(m, series)
}

// QueryReply is the reply of the canned WBS13 calls: /v2/measure getlastupdate with objects=devices,
// /v2/feature getbydevice and /v2/screen getcontentbydeviceid. The session was already checked. Any
// other model gets 403 (invalid session), a wrong action 400.
func QueryReply(m devicemodel.Model, endpoint string, f Form) Reply {
	if !m.Queries {
		return ErrorReply(m, 403, TextInvalidSession)
	}
	action := f.Get("action")
	switch {
	case endpoint == EndpointUpdate && action == "getlastupdate" && f.Get("objects") == "devices":
		return withBody(m, struct {
			Devices []int `json:"devices"`
		}{[]int{}})
	case endpoint == EndpointFeature && action == "getbydevice":
		return withBody(m, struct {
			DeviceFeatures []int `json:"device_features"`
			UserFeatures   []int `json:"user_features"`
		}{[]int{}, []int{}})
	case endpoint == EndpointScreen && action == "getcontentbydeviceid":
		return withBody(m, struct {
			UserScreens []int `json:"user_screens"`
		}{[]int{}})
	}
	return ErrorReply(m, 400, TextUnsupportedAct)
}

var reasons = map[int]string{
	200: "OK", 400: "Bad Request", 403: "Forbidden", 404: "Not Found", 413: "Payload Too Large",
	429: "Too Many Requests", 500: "Internal Server Error", 503: "Service Unavailable",
}

// WantsClose says whether the connection closes after the reply: always on the classic models, else
// when the request is HTTP/1.0 or its Connection header says "close".
func WantsClose(m devicemodel.Model, proto, connection string) bool {
	return m.Classic() || proto == "HTTP/1.0" || strings.Contains(strings.ToLower(connection), "close")
}

// Frame writes the bytes of an HTTP reply for a gateway that writes the connection itself, as the
// scales expect them: status line, Date, Content-Type, Content-Length, Cache-Control and Connection,
// in that order, then the body. Content-Length is always sent.
func Frame(status int, body []byte, closeConn bool) []byte {
	return FrameAt(time.Now(), status, "", body, closeConn)
}

// FrameAt is Frame with the clock and the content type given: "" is application/json. A plain-text
// reply (Host refused, not found, too large) passes "text/plain".
func FrameAt(now time.Time, status int, contentType string, body []byte, closeConn bool) []byte {
	if contentType == "" {
		contentType = contentTypeJSON
	}
	reason := reasons[status]
	if reason == "" {
		reason = "Status"
	}
	conn := "keep-alive"
	if closeConn {
		conn = "close"
	}
	head := "HTTP/1.1 " + strconv.Itoa(status) + " " + reason + "\r\n" +
		"Date: " + now.UTC().Format("Mon, 02 Jan 2006 15:04:05") + " GMT\r\n" +
		"Content-Type: " + contentType + "\r\n" +
		"Content-Length: " + strconv.Itoa(len(body)) + "\r\n" +
		"Cache-Control: no-store\r\n" +
		"Connection: " + conn + "\r\n\r\n"
	return append([]byte(head), body...)
}

// PlainFrame frames a plain-text reply of the scale listener: 403 for a Host that is not allowed,
// 404 for a path that is not a scale route, 413 for a body that is too large.
func PlainFrame(now time.Time, status int, closeConn bool) []byte {
	text := map[int]string{403: TextHostRefused, 404: TextNotFound, 413: TextRequestTooLarge}[status]
	return FrameAt(now, status, contentTypePlainText, []byte(text), closeConn)
}
